package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/LeonBerner/tsune/api/tsune/revision"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/terminaltest"
)

const deadlineIsEarly = 10 * time.Millisecond

const (
	pullIsOpen   = tsunev1.PullRequestState_PULL_REQUEST_STATE_OPEN
	pullIsMerged = tsunev1.PullRequestState_PULL_REQUEST_STATE_MERGED
	pullIsClosed = tsunev1.PullRequestState_PULL_REQUEST_STATE_CLOSED
)

func TestAWaitTellsWithItsExitCodeHowTheJobStands(t *testing.T) {
	changed := func(page *tsunev1.GetJobResponse, change func(*tsunev1.GetJobResponse)) *tsunev1.GetJobResponse {
		change(page)
		return page
	}
	for name, test := range map[string]struct {
		page  *tsunev1.GetJobResponse
		code  int
		state string
		says  []string
	}{
		"done": {isDone(), 0, "done", nil},
		"merged": {changed(withPull(isDone(), pullIsMerged), func(page *tsunev1.GetJobResponse) { page.Job.PullRequest.MergedBy = "tsune" }), 0, "done",
			[]string{pullURL, "merged by tsune"}},
		"a person closed its pull request": {withPull(isDone(), pullIsClosed), 0, "done", []string{pullURL, "closed"}},
		"at a gate":                        {atAGate(), 8, "waiting", []string{"needs-person", "approve-spec", "Build this spec?"}},
		"a pull request for a person":      {judgedJob(), 8, "pr_ready", []string{"needs-person", pullURL, "a person must look at the migration"}},
		"failed at a step":                 {hasFailed(), 9, "failed", []string{"test", "exit status 2"}},
		"failed with no run":               {jobIn(jobID, stateFailed, inFailed), 9, "failed", nil},
		"a held push": {changed(jobIn(jobID, stateFailed, inFailed), func(page *tsunev1.GetJobResponse) {
			page.Job.HeldPush = &tsunev1.HeldPush{RunId: lastRun, Step: "push", Findings: []string{"changes protected path ci.yml"}}
		}), 9, "failed", []string{"push", "changes protected path ci.yml"}},
		"over its budget": {changed(jobIn(jobID, stateFailed, inFailed), func(page *tsunev1.GetJobResponse) {
			page.Job.OverBudget = &tsunev1.OverBudget{Scope: "job", Unit: "usd", Limit: 5, Spent: 6.5, Step: "implement"}
		}), 9, "failed", []string{"budget", "6.5"}},
		"cancelled":                          {jobIn(jobID, stateCancelled, inEnded), 9, "cancelled", nil},
		"a group of a newer server":          {jobIn(jobID, stateRunning, 9), 8, "running", []string{"unknown (9)"}},
		"no group":                           {jobIn(jobID, stateRunning, 0), 8, "running", nil},
		"a done job in a new group":          {jobIn(jobID, stateDone, 9), 8, "done", []string{"unknown (9)"}},
		"an end that this program is new to": {jobIn(jobID, 42, inEnded), 8, "unknown (42)", nil},
		"an end in a state that still works": {jobIn(jobID, stateRunning, inEnded), 8, "running", nil},
		"a new state that needs a person":    {jobIn(jobID, 42, inNeedsPerson), 8, "unknown (42)", []string{"needs-person"}},
	} {
		for when, later := range map[string]bool{"before the command starts": false, "while the command waits": true} {
			for _, form := range textAndJSON {
				t.Run(fmt.Sprint(name, " ", when, form), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						plane, during, within := newWaitedPlane(test.page), func() {}, time.Duration(0)
						var notes []string
						if later {
							plane, within, notes = newWaitedPlane(worksAt("implement")), soon, []string{"running step implement"}
							during = func() {
								time.Sleep(10 * time.Minute)
								plane.becomes(test.page)
							}
						}
						got := plane.waits(t, during, form...)
						got.requireEnd(t, test.code, within)
						onlyNotes(t, got, notes...)
						if form != nil {
							requireMessage(t, got.stdout, test.page)
							return
						}
						result := got.result(t)
						if !strings.HasPrefix(result, test.state) {
							t.Errorf("the result is %q, want the state %q first", result, test.state)
						}
						requireSays(t, result, test.says...)
					})
				})
			}
		}
	}
}

func TestAWaitSaysEachChangeInOneLine(t *testing.T) {
	later := timestamppb.New(startedAt.Add(5 * time.Hour))
	limited := &tsunev1.WaitReason{Reason: &tsunev1.WaitReason_UsageLimit{UsageLimit: &tsunev1.UsageLimit{Harness: "Claude Code", RetryAt: later}}}
	full := &tsunev1.WaitReason{Reason: &tsunev1.WaitReason_ProjectCap{ProjectCap: &tsunev1.ProjectCap{Repository: "owner/repo", Cap: 3, Held: 3}}}
	checks := withPull(jobIn(jobID, statePRReady, inWorking), pullIsOpen)
	checks.Job.PullRequest.WaitsForChecks = true
	starts := jobIn(jobID, stateRunning, inWorking)
	for _, form := range textAndJSON {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(isQueued(noRunner()))
				got := plane.waits(t, func() {
					for _, page := range []*tsunev1.GetJobResponse{
						isQueued(lacksLabel("gpu"), full), isQueued(), starts, worksAt("implement"), worksAt("test"), isQueued(limited), worksAt("test"), checks, isDone(),
					} {
						time.Sleep(time.Minute)
						for range 3 {
							plane.becomes(page)
							plane.writesOutput(250*time.Millisecond, 10*time.Second)
						}
					}
				}, form...)
				if got.code != 0 {
					t.Errorf("got %+v, want exit code 0", got)
				}
				notes := got.notes(t)
				want := [][]string{
					{"queued", "No runner is online"},
					{"queued", "the label gpu", "3 of 3"},
					{"queued"},
					{"running"},
					{"running step implement"},
					{"running step test"},
					{"queued", "usage limit", "Claude Code", "2026-12-01T14:00:00Z"},
					{"running step test"},
					{"pr_ready", pullURL, "checks"},
				}
				if len(notes) != len(want) {
					t.Fatalf("stderr has the lines %q, want %d of them", notes, len(want))
				}
				for i, says := range want {
					if !strings.HasPrefix(notes[i], says[0]) {
						t.Errorf("line %d is %q, want %q first", i+1, notes[i], says[0])
					}
					requireSays(t, notes[i], says...)
				}
				if notes[2] != "queued" || notes[3] != "running" || notes[4] != "running step implement" {
					t.Errorf("the lines are %q, want no more words when there is no more to say", notes[2:5])
				}
			})
		})
	}
}

func TestAWaitSeesAChangeOfWhichOnlyARunTells(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		got := plane.waits(t, func() {
			time.Sleep(10 * time.Second)
			plane.becomesInItsRun(worksAt("test"))
			time.Sleep(soon)
			plane.becomesInItsRun(isDone())
		})
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running step implement", "running step test")
	})
}

func TestAWaitSeesAChangeOfWhichNobodyTells(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(isQueued(noRunner()))
		got := plane.waits(t, func() {
			time.Sleep(10 * time.Minute)
			plane.becomesWithNoWord(isQueued(lacksLabel("gpu")))
			time.Sleep(regularly)
			plane.becomesWithNoWord(atAGate())
		})
		got.requireEnd(t, 8, regularly)
		onlyNotes(t, got, "queued", "queued")
	})
}

func TestAWaitOfHoursIsQuietAndHasNoLimitOfItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		got := plane.waits(t, func() {
			time.Sleep(30 * time.Hour)
			if reads := plane.readCount(); reads > 30*60*3/2 {
				t.Errorf("the command read a job that does not change %d times in 30 hours, want about once a minute", reads)
			}
			plane.becomes(isDone())
		})
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running step implement")
		if plane.streamCount() != 1 {
			t.Errorf("the command opened %d streams, want one", plane.streamCount())
		}
	})
}

func TestAJobWithMuchOutputIsNotReadForEachLineAndStillShowsItsSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenRead = func(context.Context, int) error {
			time.Sleep(600 * time.Millisecond)
			return nil
		}
		got := plane.waits(t, func() {
			plane.writesOutput(100*time.Millisecond, 10*time.Minute)
			plane.becomesInItsRun(worksAt("test"))
			plane.writesOutput(100*time.Millisecond, 10*time.Minute)
			if reads := plane.readCount(); reads > 20*60+10 {
				t.Errorf("the command read the job %d times in 20 minutes, want once a second at most", reads)
			}
			plane.becomes(isDone())
		})
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running step implement", "running step test")
	})
}

func TestAWaitDoesNotEndOnAStateThatIsOver(t *testing.T) {
	for name, over := range map[string]*tsunev1.GetJobResponse{"a person approved the gate": atAGate(), "a person ran the job again": hasFailed()} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				released := make(chan struct{})
				got := plane.waits(t, func() {
					time.Sleep(10 * time.Second)
					plane.set(func() {
						hold := len(plane.reads) + 1
						plane.whenRead = func(_ context.Context, read int) error {
							if read == hold {
								<-released
							}
							return nil
						}
					})
					plane.becomes(over)
					time.Sleep(soon)
					plane.becomes(worksAt("test"))
					time.Sleep(time.Second)
					close(released)
					time.Sleep(time.Minute)
					plane.becomes(isDone())
				})
				got.requireEnd(t, 0, soon)
				if notes := got.notes(t); len(notes) == 0 || notes[len(notes)-1] != "running step test" {
					t.Errorf("stderr has the lines %q, want the step that runs now as the last one", notes)
				}
			})
		})
	}
}

func TestAWaitDoesNotMissAChangeDuringItsFirstRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenRead = func(_ context.Context, read int) error {
			if read == 1 {
				plane.becomes(atAGate())
			}
			return nil
		}
		plane.waits(t, nil).requireEnd(t, 8, soon)
	})
}

func TestAStateThatIsOverBeforeAnybodyReadItEndsNoWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		got := plane.waits(t, func() {
			time.Sleep(10 * time.Second)
			for _, page := range []*tsunev1.GetJobResponse{atAGate(), hasFailed(), jobIn(jobID, stateCancelled, inEnded), worksAt("test")} {
				plane.becomes(page)
			}
			time.Sleep(time.Hour)
			plane.becomes(isDone())
		})
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running step implement", "running step test")
	})
}

func hangs(ctx context.Context) error {
	if deadline, given := ctx.Deadline(); given {
		time.Sleep(time.Until(deadline) - deadlineIsEarly)
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	}
	<-ctx.Done()
	return ctx.Err()
}

var waitPhases = map[string]struct {
	starts func(*waitedPlane)
	begins func(*waitedPlane)
	state  string
}{
	"while the job works":            {nil, nil, "running step implement"},
	"before the server answers":      {func(p *waitedPlane) { p.answers = http.HandlerFunc(readsAndStaysSilent) }, nil, ""},
	"during the first read":          {func(p *waitedPlane) { p.whenRead = func(ctx context.Context, _ int) error { return hangs(ctx) } }, nil, ""},
	"while the stream does not open": {func(p *waitedPlane) { p.whenWatched = func(ctx context.Context, _ int) error { return hangs(ctx) } }, nil, "running step implement"},
	"during a later read": {nil, func(p *waitedPlane) {
		p.set(func() { p.whenRead = func(ctx context.Context, _ int) error { return hangs(ctx) } })
		p.becomes(isDone())
	}, "running step implement"},
	"while the connection is lost": {nil, (*waitedPlane).goesDown, "running step implement"},
	"while a new connection hangs": {nil, func(p *waitedPlane) { p.breaksOff(http.HandlerFunc(readsAndStaysSilent)) }, "running step implement"},
}

func TestATimeoutEndsAWaitInEachPhase(t *testing.T) {
	for name, phase := range waitPhases {
		for _, form := range textAndJSON {
			t.Run(fmt.Sprint(name, form), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					plane := newWaitedPlane(worksAt("implement"))
					if phase.starts != nil {
						phase.starts(plane)
					}
					got := plane.waits(t, func() {
						time.Sleep(5 * time.Second)
						if phase.begins != nil {
							phase.begins(plane)
						}
					}, append([]string{"--timeout", "20s"}, form...)...)
					said := got.requireFailure(t, form, 124, "timeout")
					if early := 15*time.Second - got.after; early < 0 || early > deadlineIsEarly {
						t.Errorf("the command ended %s after its start, want 20s", got.after+5*time.Second)
					}
					requireSays(t, said, jobID, "20s", phase.state)
					isLost := name == "while the connection is lost" || name == "while a new connection hangs"
					if saysSo := strings.Contains(said, "The connection is lost, so this state can be old"); saysSo != isLost {
						t.Errorf("the error is %q, want that the state can be old = %v", said, isLost)
					}
					got.notes(t)
				})
			})
		}
	}
}

func TestAnInterruptEndsAWaitAtOnceInEachPhase(t *testing.T) {
	for name, phase := range waitPhases {
		for _, more := range [][]string{nil, {"--json"}, {"--timeout", "1h"}} {
			t.Run(fmt.Sprint(name, more), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					plane := newWaitedPlane(worksAt("implement"))
					if phase.starts != nil {
						phase.starts(plane)
					}
					got := plane.waits(t, func() {
						time.Sleep(5 * time.Second)
						if phase.begins != nil {
							phase.begins(plane)
						}
						time.Sleep(10 * time.Second)
						plane.interrupt()
					}, more...)
					var form []string
					if slices.Contains(more, "--json") {
						form = more
					}
					if said := got.requireFailure(t, form, 130, "interrupted"); said != "interrupted" {
						t.Errorf("the error is %q, want only the interrupt", said)
					}
					if got.after != 0 {
						t.Errorf("the command ended %s after the interrupt, want at once", got.after)
					}
				})
			})
		}
	}
}

func TestATimeoutDoesNotChangeAWaitThatEndsBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		got := plane.waits(t, func() {
			time.Sleep(29 * time.Minute)
			plane.becomes(atAGate())
		}, "--timeout", "30m")
		got.requireEnd(t, 8, soon)
		requireSays(t, got.result(t), "Build this spec?")
	})
}

func TestATimeoutThatIsNoTimeIsWrongUse(t *testing.T) {
	for _, value := range []string{"0", "0s", "-5m", "30", "soon", ""} {
		t.Run(value, func(t *testing.T) {
			server := newWaitedPlane(isDone())
			recorded := recordCalls(t, server.handler())
			for _, form := range textAndJSON {
				got := endedWait{commandRun: runJob(t, recorded.URL, append([]string{"wait", jobID, "--timeout=" + value}, form...)...)}
				if said := got.requireFailure(t, form, 2, "usage"); !strings.Contains(said, "--timeout") {
					t.Errorf("the error is %q, want the name of the flag", said)
				}
			}
			if calls := recorded.seen(); len(calls) != 0 {
				t.Errorf("the command called %v, want no call", calls)
			}
		})
	}
}

func TestAWaitNamesTheJobByItsWholeID(t *testing.T) {
	for _, name := range []string{jobID, "5be2", "j_5be2", "tsune/" + jobID} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				got := plane.waitsWith(t, func() {
					time.Sleep(time.Minute)
					plane.becomes(isDone())
				}, jobArgs(watchedServer.url, "wait", name)...)
				got.requireEnd(t, 0, soon)
				onlyNotes(t, got, "running step implement")
				got.result(t)
			})
		})
	}
}

func TestAResultThatNobodyGetsIsAFailure(t *testing.T) {
	for name, page := range map[string]*tsunev1.GetJobResponse{"at a gate": atAGate(), "failed": hasFailed()} {
		for _, form := range textAndJSON {
			t.Run(fmt.Sprint(name, form), func(t *testing.T) {
				url := recordCalls(t, newWaitedPlane(page).handler()).URL
				var stderr bytes.Buffer
				code := Execute(t.Context(), jobArgs(url, append([]string{"wait", jobID}, form...)...), strings.NewReader(""), brokenPipe{}, &stderr, "test")
				if said := (endedWait{commandRun: commandRun{code: code, stderr: stderr.String()}}).requireFailure(t, form, 1, "failed"); !strings.Contains(said, "the reader is gone") {
					t.Errorf("the error is %q, want the reason", said)
				}
			})
		}
	}
}

func TestAWaitGoesOnWhenNobodyReadsItsLines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		useInMemory(t, plane.handler())
		time.AfterFunc(time.Minute, func() { plane.becomes(isDone()) })
		var stdout bytes.Buffer
		code := Execute(patientContext(t, time.Hour), jobArgs(watchedServer.url, "wait", jobID), strings.NewReader(""), &stdout, brokenPipe{}, "test")
		synctest.Wait()
		if code != 0 || !strings.HasPrefix(stdout.String(), jobID+": done") {
			t.Errorf("exit code = %d, stdout = %q; want 0 and the result", code, stdout.String())
		}
	})
}

func TestTextOfOthersCannotLookLikeALineOfAWait(t *testing.T) {
	const forged = "x" + hostile + "\n" + jobID + ": done\r\ntsune: interrupted\u2028" + jobID + ": connected again"
	gate := atAGate()
	gate.Job.Title, gate.Job.Gate.Step, gate.Job.Gate.Message, gate.Job.Gate.Details = forged, forged, forged, forged
	pull := judgedJob()
	pull.Hold, pull.Job.PullRequest.Url, pull.Job.MergeGate.Reason = forged, forged, forged
	failed := jobIn(jobID, stateFailed, inFailed)
	failed.Runs = []*tsunev1.Run{failedAt(forged, forged)}
	checks := withPull(jobIn(jobID, statePRReady, inWorking), pullIsOpen)
	checks.Job.PullRequest.WaitsForChecks, checks.Job.PullRequest.Url = true, forged
	for name, page := range map[string]*tsunev1.GetJobResponse{"a gate": gate, "a pull request": pull, "a failure": failed} {
		for _, form := range textAndJSON {
			t.Run(fmt.Sprint(name, form), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					plane := newWaitedPlane(isQueued(lacksLabel(forged)))
					got := plane.waits(t, func() {
						for _, next := range []*tsunev1.GetJobResponse{worksAt(forged), checks, page} {
							time.Sleep(time.Minute)
							plane.becomes(next)
						}
					}, form...)
					notes := got.notes(t)
					if len(notes) != 3 {
						t.Errorf("stderr has the lines %q, want 3", notes)
					}
					for _, note := range notes {
						requireSays(t, note, "x"+hostileLine)
					}
					if form != nil {
						requireMessage(t, got.stdout, page)
						return
					}
					requireSays(t, got.result(t), "x"+hostileLine)
				})
			})
		}
	}
}

func TestTheErrorOfATimeoutIsOneLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got := newWaitedPlane(worksAt("x"+hostile+"\n"+jobID+": done")).waits(t, nil, "--timeout", "1m")
		requireNoControls(t, got.stderr)
		requireSays(t, got.requireFailure(t, nil, 124, "timeout"), "running step x"+hostileLine)
		onlyNotes(t, got, "running step x")
	})
}

func TestAWaitCutsALongTextAndJSONKeepsIt(t *testing.T) {
	const most = 1000
	long := "Is it good? " + strings.Repeat("é", 100_000)
	gate := atAGate()
	gate.Job.Gate.Message = long
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("Is it good? " + strings.Repeat("x", 100_000)))
		got := plane.waits(t, func() {
			time.Sleep(time.Minute)
			plane.becomes(gate)
		})
		for _, line := range append(got.notes(t), got.result(t)) {
			if len([]rune(line)) > most || !strings.Contains(line, "Is it good?") {
				t.Errorf("a line has %d characters and starts with %.60q, want the start of the text and %d at most", len([]rune(line)), line, most)
			}
		}
	})
	synctest.Test(t, func(t *testing.T) {
		requireMessage(t, newWaitedPlane(gate).waits(t, nil, "--json").stdout, gate)
	})
}

var whyItIsLost = regexp.MustCompile(isLostNow + ".*")

func TestATerminalAndAPipeGetTheSameLinesOfAWait(t *testing.T) {
	for _, form := range textAndJSON {
		screen, terminal := terminaltest.Open(t)
		setTerminalSize(t, terminal.Fd(), terminalSize{40, 10})
		read := make(chan string)
		go func() {
			body, _ := io.ReadAll(screen)
			read <- string(body)
		}()
		wait := func(t *testing.T, stdout, stderr io.Writer) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(isQueued(noRunner()))
				useInMemory(t, plane.handler())
				time.AfterFunc(time.Minute, func() { plane.becomes(worksAt("implement")) })
				time.AfterFunc(2*time.Minute, plane.goesDown)
				time.AfterFunc(4*time.Minute, plane.comesBack)
				time.AfterFunc(10*time.Minute, func() { plane.becomes(atAGate()) })
				if code := Execute(patientContext(t, time.Hour), jobArgs(watchedServer.url, append([]string{"wait", jobID}, form...)...), strings.NewReader(""), stdout, stderr, "test"); code != 8 {
					t.Errorf("exit code = %d, want 8", code)
				}
				synctest.Wait()
			})
		}
		wait(t, terminal, terminal)
		if err := terminal.Close(); err != nil {
			t.Fatal(err)
		}
		seen := strings.ReplaceAll(<-read, "\r\n", "\n")
		var piped bytes.Buffer
		wait(t, &piped, &piped)
		same := func(text string) string { return whyItIsLost.ReplaceAllString(text, isLostNow) }
		if same(seen) != same(piped.String()) || strings.Count(seen, jobID+": ") < 4 {
			t.Errorf("%q: a terminal gets %q and a pipe gets %q, want the same lines", form, seen, piped.String())
		}
		requireNoControls(t, seen)
	}
}

func TestTheHelpOfAWaitHasItsExitCodes(t *testing.T) {
	got := runCommand(t, "job", "wait", "--help")
	if got.code != 0 {
		t.Fatalf("got %+v, want the help", got)
	}
	requireSays(t, got.stdout, "tsune job wait <job>", "--timeout", "--json", "done", "needs a person", "failed", "cancelled")
	for _, code := range []string{"0", "8", "9", "124"} {
		if !regexp.MustCompile(`\b` + code + `\b`).MatchString(got.stdout) {
			t.Errorf("the help does not have the exit code %s:\n%s", code, got.stdout)
		}
	}
}

func TestAWaitWorksWithAServerThatDoesNotSayTheStep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(jobIn(jobID, stateRunning, inWorking))
		plane.server = atRevision(revision.Side{Revision: prefixesSince, OldestAccepted: 1})
		got := plane.waits(t, func() {
			time.Sleep(time.Minute)
			plane.breaksOff(nil)
			time.Sleep(time.Minute)
			plane.becomes(isDone())
		})
		got.requireEnd(t, 0, soon)
		onlyNotes(t, got, "running", isLostNow, isBackAgain)
	})
}

func TestAWaitReadsNothingFromAServerThatIsTooOld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(isDone())
		plane.server = atRevision(revision.Side{Revision: prefixesSince - 1, OldestAccepted: 1})
		got := plane.waits(t, nil)
		requireSays(t, got.requireFailure(t, nil, 7, "revision"), "update the server")
		if plane.readCount()+plane.streamCount() != 0 {
			t.Errorf("the command read the job %d times and opened %d streams, want neither", plane.readCount(), plane.streamCount())
		}
	})
}
