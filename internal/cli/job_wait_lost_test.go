package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	"github.com/LeonBerner/tsune/api/tsune/revision"
)

const (
	isLostNow   = "lost the connection"
	isBackAgain = "connected again"
)

func TestAWaitSaysOnceThatTheConnectionIsLostAndOnceThatItIsBack(t *testing.T) {
	restarting := func() error { return connect.NewError(connect.CodeUnavailable, errors.New("tsune is shutting down")) }
	for name, test := range map[string]struct {
		breaks, repairs func(*waitedPlane)
		says            string
	}{
		"the server is away":         {(*waitedPlane).goesDown, (*waitedPlane).comesBack, "could not reach control plane"},
		"a proxy has no server":      {func(p *waitedPlane) { p.breaksOff(signInPage(http.StatusBadGateway)) }, (*waitedPlane).comesBack, "could not reach control plane"},
		"a proxy asks for a sign-in": {func(p *waitedPlane) { p.breaksOff(signInPage(http.StatusUnauthorized)) }, (*waitedPlane).comesBack, ""},
		"a new connection hangs":     {func(p *waitedPlane) { p.breaksOff(http.HandlerFunc(readsAndStaysSilent)) }, (*waitedPlane).comesBack, "could not reach control plane"},
		"the server refuses streams and reads": {func(p *waitedPlane) {
			p.set(func() {
				p.whenRead = func(context.Context, int) error { return restarting() }
				p.whenWatched = func(context.Context, int) error { return restarting() }
			})
			p.breaksOff(nil)
		}, func(p *waitedPlane) { p.set(func() { p.whenRead, p.whenWatched = nil, nil }) }, ""},
		"only the reads fail": {func(p *waitedPlane) {
			p.set(func() {
				p.whenRead = func(_ context.Context, read int) error {
					if read%2 == 0 {
						return connect.NewError(connect.CodeInternal, errors.New("internal error"))
					}
					return connect.NewError(connect.CodeUnavailable, fmt.Errorf("the forge does not answer, try %d", read))
				}
			})
			p.becomes(worksAt("implement"))
			p.writesOutput(time.Minute, 10*time.Minute)
		}, func(p *waitedPlane) { p.set(func() { p.whenRead = nil }) }, ""},
	} {
		for _, form := range textAndJSON {
			t.Run(fmt.Sprint(name, form), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					plane := newWaitedPlane(worksAt("implement"))
					got := plane.waits(t, func() {
						for range 2 {
							time.Sleep(10 * time.Minute)
							before := plane.readCount() + plane.streamCount()
							test.breaks(plane)
							time.Sleep(20 * time.Minute)
							if tries := plane.readCount() + plane.streamCount() - before; tries > 200 {
								t.Errorf("the command called a server with a fault %d times in 20 minutes, want longer and longer waits", tries)
							}
							test.repairs(plane)
						}
						time.Sleep(10 * time.Minute)
						plane.becomes(isDone())
					}, form...)
					got.requireEnd(t, 0, soon)
					onlyNotes(t, got, "running step implement", isLostNow, isBackAgain, isLostNow, isBackAgain)
					if notes := got.notes(t); len(notes) > 1 {
						requireSays(t, notes[1], test.says)
						if len(notes[1]) < len(isLostNow)+10 {
							t.Errorf("the line is %q, want also the reason", notes[1])
						}
					}
				})
			})
		}
	}
}

func TestTheFirstConnectionOfAWaitMustWork(t *testing.T) {
	for name, test := range map[string]struct {
		starts func(*waitedPlane)
		within time.Duration
		code   string
	}{
		"nothing listens": {func(p *waitedPlane) { p.answers = http.HandlerFunc(nothingListens) }, 0, "unreachable"},
		"it hangs":        {func(p *waitedPlane) { p.answers = http.HandlerFunc(readsAndStaysSilent) }, operatorCallTimeout, "unreachable"},
		"the server cannot do the work now": {func(p *waitedPlane) {
			p.whenRead = func(context.Context, int) error {
				return connect.NewError(connect.CodeUnavailable, errors.New("the forge does not answer"))
			}
		}, 0, "unavailable"},
	} {
		for _, form := range textAndJSON {
			t.Run(fmt.Sprint(name, form), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					plane := newWaitedPlane(worksAt("implement"))
					test.starts(plane)
					got := plane.waits(t, nil, form...)
					got.requireFailure(t, form, 5, test.code)
					got.requireEnd(t, 5, test.within)
					onlyNotes(t, got)
				})
			})
		}
	}
}

func TestAWaitReadsTheJobAgainAfterALostConnection(t *testing.T) {
	for name, test := range map[string]struct {
		during []func(*waitedPlane)
		code   int
		after  string
	}{
		"it is done":                     {[]func(*waitedPlane){func(p *waitedPlane) { p.becomes(isDone()) }}, 0, ""},
		"it is at a gate, with no event": {[]func(*waitedPlane){func(p *waitedPlane) { p.becomesWithNoWord(atAGate()) }}, 8, ""},
		"a person approved its gate": {[]func(*waitedPlane){
			func(p *waitedPlane) { p.becomes(atAGate()) }, func(p *waitedPlane) { p.becomes(worksAt("test")) },
		}, 0, "running step test"},
		"a person ran it again": {[]func(*waitedPlane){
			func(p *waitedPlane) { p.becomes(hasFailed()) }, func(p *waitedPlane) { p.becomes(isQueued()) },
		}, 0, "queued"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				back := time.Now()
				got := plane.waits(t, func() {
					time.Sleep(time.Minute)
					plane.goesDown()
					for _, change := range test.during {
						time.Sleep(time.Minute)
						change(plane)
					}
					plane.comesBack()
					back = time.Now()
					if test.after != "" {
						time.Sleep(10 * time.Minute)
						plane.becomes(isDone())
					}
				})
				within, notes := time.Minute, got.notes(t)
				if test.after != "" {
					within = soon
					if !slices.Contains(notes, test.after) || !slices.Contains(notes, isBackAgain) {
						t.Errorf("stderr has the lines %q, want also %q and %q", notes, isBackAgain, test.after)
					}
				}
				got.requireEnd(t, test.code, within)
				notes = slices.DeleteFunc(notes, func(line string) bool { return line == isBackAgain || line == test.after })
				if len(got.notes(t))-len(notes) > 2 || !slices.EqualFunc(notes, []string{"running step implement", isLostNow}, strings.HasPrefix) {
					t.Errorf("stderr has the lines %q, want each change once", got.notes(t))
				}
				if time.Since(back) > 12*time.Minute {
					t.Errorf("the command ended %s after the server was back", time.Since(back))
				}
			})
		})
	}
}

func TestAStreamThatCannotOpenAtFirstIsALostConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenWatched = func(_ context.Context, stream int) error {
			if stream < 4 {
				return connect.NewError(connect.CodeUnavailable, errors.New("tsune is shutting down"))
			}
			return nil
		}
		got := plane.waits(t, func() {
			time.Sleep(5 * time.Minute)
			plane.becomes(isDone())
		})
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running step implement", isLostNow, isBackAgain)
	})
}

func TestAWaitEndsAlsoWhereAProxyLetsNoStreamThrough(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenWatched = func(context.Context, int) error {
			return connect.NewError(connect.CodeUnavailable, errors.New("no streams here"))
		}
		got := plane.waits(t, func() {
			time.Sleep(time.Hour)
			plane.becomes(atAGate())
		})
		got.requireEnd(t, 8, regularly)
		onlyNotes(t, got, "running step implement", isLostNow)
	})
}

func TestAWaitGoesOnAfterAReadThatGetsNoAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenRead = func(ctx context.Context, read int) error {
			if read == 2 {
				return hangs(ctx)
			}
			return nil
		}
		got := plane.waits(t, func() {
			time.Sleep(10 * time.Second)
			plane.becomes(isDone())
		})
		got.requireEnd(t, 0, regularly)
	})
}

func TestAWaitHasAClearEndWhenNoTryCanHelp(t *testing.T) {
	refuses := func(p *waitedPlane, code connect.Code, reason string) {
		refusal := func() error { return connect.NewError(code, errors.New(reason)) }
		p.set(func() {
			p.whenRead = func(context.Context, int) error { return refusal() }
			p.whenWatched = func(context.Context, int) error { return refusal() }
		})
		p.breaksOff(nil)
	}
	moves := func(p *waitedPlane, server revision.Side) {
		p.set(func() { p.server = atRevision(server) })
		p.breaksOff(nil)
	}
	for name, test := range map[string]struct {
		happens func(*waitedPlane)
		within  time.Duration
		code    int
		name    string
		says    []string
	}{
		"somebody deletes the job":      {(*waitedPlane).isDeleted, soon, 3, "not_found", []string{jobID}},
		"nobody tells that it is gone":  {func(p *waitedPlane) { p.set(func() { p.page = nil }) }, regularly, 3, "not_found", []string{jobID}},
		"the server refuses the token":  {func(p *waitedPlane) { refuses(p, connect.CodeUnauthenticated, "the token is revoked") }, soon, 6, "not_allowed", []string{"the token is revoked"}},
		"the person cannot read it now": {func(p *waitedPlane) { refuses(p, connect.CodePermissionDenied, "you cannot read this job") }, soon, 6, "not_allowed", []string{"you cannot read this job"}},
		"another server has no such job": {func(p *waitedPlane) {
			p.set(func() { p.page, p.seq = nil, 0 })
			p.breaksOff(nil)
		}, soon, 3, "not_found", []string{jobID}},
		"the server has an older copy of the database": {func(p *waitedPlane) {
			p.set(func() { p.seq = 2 })
			p.breaksOff(nil)
		}, soon, 1, "failed", []string{jobID, "database"}},
		"a newer server refuses this program": {func(p *waitedPlane) {
			moves(p, revision.Side{Revision: clientRevision.Revision + 5, OldestAccepted: clientRevision.Revision + 1})
		}, soon, 7, "revision", []string{"update the client"}},
		"the server went back to an old version": {func(p *waitedPlane) {
			moves(p, revision.Side{Revision: prefixesSince - 1, OldestAccepted: 1})
		}, soon, 7, "revision", []string{"update the server"}},
	} {
		for _, form := range textAndJSON {
			t.Run(fmt.Sprint(name, form), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					plane := newWaitedPlane(worksAt("implement"))
					got := plane.waits(t, func() {
						time.Sleep(10*time.Minute + 30*time.Second)
						test.happens(plane)
					}, append([]string{"--timeout", "10h"}, form...)...)
					requireSays(t, got.requireFailure(t, form, test.code, test.name), test.says...)
					got.requireEnd(t, test.code, test.within)
					if notes := got.notes(t); len(notes) == 0 || notes[0] != "running step implement" || len(notes) > 2 {
						t.Errorf("stderr has the lines %q, want the step and at most that the connection was lost", notes)
					}
				})
			})
		}
	}
}

func TestTextOfTheServerCannotLookLikeALineOfAWait(t *testing.T) {
	const forged = "gone" + hostile + "\n" + jobID + ": connected again\ntsune: interrupted"
	for code, exit := range map[connect.Code]int{connect.CodePermissionDenied: 6, connect.CodeInvalidArgument: 1} {
		t.Run(code.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				plane.whenWatched = func(_ context.Context, stream int) error {
					switch stream {
					case 1:
						return connect.NewError(connect.CodeUnavailable, errors.New(forged))
					case 2:
						return nil
					}
					return connect.NewError(code, errors.New(forged))
				}
				got := plane.waits(t, func() {
					time.Sleep(time.Minute)
					plane.breaksOff(nil)
				})
				got.requireEnd(t, exit, soon)
				requireNoControls(t, got.stderr)
				notes, said, failed := strings.Cut(got.stderr, "\ntsune: ")
				if !failed || strings.Contains(said, "\ntsune: ") {
					t.Fatalf("stderr = %q, want one error at its end", got.stderr)
				}
				for line := range strings.SplitSeq(notes, "\n") {
					if !strings.HasPrefix(line, jobID+": ") {
						t.Errorf("text of the server starts a line: %q", line)
					}
				}
				if back := strings.Count("\n"+got.stderr, "\n"+jobID+": "+isBackAgain); back != 1 || strings.Contains(said, "\n"+jobID) {
					t.Errorf("stderr says %d times that the connection is back, want once: %q", back, got.stderr)
				}
			})
		})
	}
}

func TestAWaitFindsTheServerOfThisMachineAgain(t *testing.T) {
	clearServerVariables(t)
	const first, second = "127.0.0.1:41001", "127.0.0.1:41002"
	configPath := writeStateFiles(t, "", "mch_first")
	writeState(t, stateFileOf(configPath), "http://"+first)
	synctest.Test(t, func(t *testing.T) {
		unlock := lockFile(t, stateFileOf(configPath), syscall.LOCK_EX)
		plane := newWaitedPlane(worksAt("implement"))
		serves, token := first, "mch_first"
		answers := plane.handler()
		guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			plane.mu.Lock()
			here, bearer := r.Host == serves, r.Header.Get("Authorization") == "Bearer "+token
			plane.mu.Unlock()
			if !here {
				nothingListens(w, r)
			}
			if bearer {
				r.Header.Set("Authorization", "Bearer "+secretToken)
			}
			answers.ServeHTTP(w, r)
		})
		got := plane.waitsOn(t, guard, func() {
			time.Sleep(time.Minute)
			unlock()
			plane.goesDown()
			time.Sleep(time.Minute)
			plane.set(func() { serves, token = second, "mch_second" })
			writeState(t, stateFileOf(configPath), "http://"+second)
			if err := os.WriteFile(strings.Replace(stateFileOf(configPath), controlPlaneStateFile, commandsTokenFile, 1), []byte("mch_second\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			lockFile(t, stateFileOf(configPath), syscall.LOCK_EX)
			plane.comesBack()
			time.Sleep(5 * time.Minute)
			plane.becomes(worksAt("test"))
			time.Sleep(time.Minute)
			plane.becomes(isDone())
		}, "job", "wait", jobID, "--config", configPath)
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running step implement", isLostNow, isBackAgain, "running step test")
	})
}
