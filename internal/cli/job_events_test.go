package cli

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const eventsOnAPage = 3

func (p *waitedPlane) ListJobEvents(_ context.Context, request *connect.Request[tsunev1.ListJobEventsRequest]) (*connect.Response[tsunev1.ListJobEventsResponse], error) {
	if err := p.allows(request.Header()); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.isHere(request.Msg.JobId); err != nil {
		return nil, err
	}
	if request.Msg.AfterSeq > p.seq {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("after_seq is not in the log"))
	}
	answer := &tsunev1.ListJobEventsResponse{NextSeq: request.Msg.AfterSeq}
	for answer.NextSeq < p.seq && len(answer.Events) < eventsOnAPage {
		answer.NextSeq++
		answer.Events = append(answer.Events, changedAt(answer.NextSeq).Event)
	}
	answer.HasMore = answer.NextSeq < p.seq
	if p.afterList != nil && !answer.HasMore {
		after := p.afterList
		p.afterList = nil
		after()
	}
	return connect.NewResponse(answer), nil
}

func (p *waitedPlane) events(t *testing.T, during func(), more ...string) endedWait {
	t.Helper()
	return p.waitsWith(t, during, slices.Concat([]string{"job", "events", jobID, "--url", watchedServer.url, "--token", secretToken}, more)...)
}

func requireSeqs(t *testing.T, stdout string, from, to int64) {
	t.Helper()
	var got, want []int64
	for line := range strings.Lines(stdout) {
		var event struct {
			Seq int64 `json:"seq,string"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("the line %q is no event: %v", line, err)
		}
		got = append(got, event.Seq)
	}
	for seq := from; seq <= to; seq++ {
		want = append(want, seq)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the events are %v, want %v", got, want)
	}
}

func TestAFollowPrintsEachEventOnceAndEndsWhenTsuneStopsItsWork(t *testing.T) {
	for name, end := range map[string]*tsunev1.GetJobResponse{
		"needs a person": jobIn(jobID, stateWaiting, inNeedsPerson), "failed": hasFailed(), "ended": isDone(),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				got := plane.events(t, func() {
					time.Sleep(time.Minute)
					plane.becomes(worksAt("test"))
					time.Sleep(time.Minute)
					plane.goesDown()
					for range 2 * eventsOnAPage {
						plane.becomes(worksAt("test"))
					}
					time.Sleep(time.Minute)
					plane.comesBack()
					time.Sleep(time.Minute)
					plane.becomes(worksAt("publish"))
					plane.becomes(end)
				}, "--follow")
				got.requireEnd(t, 0, soon)
				requireSeqs(t, got.stdout, 1, plane.seq)
				onlyNotes(t, got, isLostNow, isBackAgain)
			})
		})
	}
}

func TestAFollowOfAJobThatEndsDuringAReadHasItsLastEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.afterList = func() {
			plane.page = isDone()
			plane.seq++
			plane.tellLocked(changedAt(plane.seq))
		}
		got := plane.events(t, nil, "--follow")
		got.requireEnd(t, 0, soon)
		requireSeqs(t, got.stdout, 1, 5)
	})
}

func TestAFollowOfAJobThatEndsDuringABreakSaysThatTheConnectionIsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		got := plane.events(t, func() {
			time.Sleep(time.Minute)
			plane.goesDown()
			plane.becomes(isDone())
			time.Sleep(time.Minute)
			plane.comesBack()
		}, "--follow")
		got.requireEnd(t, 0, 5*time.Minute)
		requireSeqs(t, got.stdout, 1, plane.seq)
		onlyNotes(t, got, isLostNow, isBackAgain)
	})
}

func TestTheEventsUntilNowEndAlsoWhileTheJobWorks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		for from, more := range map[int64][]string{1: nil, 3: {"--after", "2"}} {
			got := plane.events(t, nil, more...)
			got.requireEnd(t, 0, 0)
			requireSeqs(t, got.stdout, from, eventsOnAPage+1)
		}
	})
}

func TestTheExitCodesOfAFollow(t *testing.T) {
	for name, test := range map[string]struct {
		happens func(*waitedPlane)
		code    int
		name    string
	}{
		"somebody deletes the job": {(*waitedPlane).isDeleted, 3, "not_found"},
		"Ctrl+C":                   {func(p *waitedPlane) { p.interrupt() }, 130, "interrupted"},
		"the server has an older copy of the database": {func(p *waitedPlane) {
			p.set(func() { p.seq = 2 })
			p.breaksOff(nil)
		}, 1, "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				got := plane.events(t, func() {
					time.Sleep(10 * time.Minute)
					test.happens(plane)
				}, "--follow", "--json")
				got.requireEnd(t, test.code, soon)
				requireErrorObject(t, got.commandRun, test.code, test.name)
				requireSeqs(t, got.stdout, 1, 4)
			})
		})
	}
	for name, test := range map[string]struct {
		before func(*waitedPlane)
		more   []string
		code   int
		name   string
	}{
		"the first connection does not work": {(*waitedPlane).goesDown, nil, 5, "unreachable"},
		"a seq after the log":                {nil, []string{"--after", "9"}, 2, "usage"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				plane := newWaitedPlane(worksAt("implement"))
				handler := plane.handler()
				if test.before != nil {
					test.before(plane)
				}
				args := slices.Concat([]string{"job", "events", jobID, "--follow", "--json", "--url", watchedServer.url, "--token", secretToken}, test.more)
				requireError(t, plane.waitsOn(t, handler, nil, args...).commandRun, test.code, test.name)
			})
		})
	}
}
