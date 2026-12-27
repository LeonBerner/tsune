package cli

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/tui"
)

type outputReads struct {
	pages   []*tsunev1.GetRunOutputResponse
	takes   time.Duration
	refuses error
	count   int
}

func (p *inboxPlane) GetRunOutput(ctx context.Context, request *connect.Request[tsunev1.GetRunOutputRequest]) (*connect.Response[tsunev1.GetRunOutputResponse], error) {
	p.mu.Lock()
	p.outputs.count++
	reads, at := p.outputs, int(request.Msg.AfterCursor)
	p.mu.Unlock()
	select {
	case <-time.After(reads.takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	switch {
	case reads.refuses != nil:
		return nil, reads.refuses
	case at < len(reads.pages):
		return connect.NewResponse(reads.pages[at]), nil
	}
	return connect.NewResponse(&tsunev1.GetRunOutputResponse{RunState: tsunev1.RunState_RUN_STATE_RUNNING, NextCursor: int64(at)}), nil
}

func (p *inboxPlane) prints(state tsunev1.RunState, texts ...string) {
	p.set(func() {
		for i, text := range texts {
			p.outputs.pages = append(p.outputs.pages, &tsunev1.GetRunOutputResponse{Output: text, RunState: state, HasMore: i < len(texts)-1, NextCursor: int64(len(p.outputs.pages)) + 1})
		}
	})
}

func (p *inboxPlane) outputsRead() (count int) {
	p.set(func() { count = p.outputs.count })
	return count
}

func readsAStep(t *testing.T, test func(t *testing.T, plane *inboxPlane, inbox *follows)) {
	t.Helper()
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		inbox.opens("j_1")
		time.Sleep(5 * time.Minute)
		if plane.outputsRead() != 0 {
			t.Fatal("the port reads an output before the person asks for it")
		}
		test(t, plane, inbox)
	})
}

func requireOutput(t *testing.T, inbox *follows, want string, state tui.OutputState) {
	t.Helper()
	var recorder tui.Recorder
	recorder.Add(want)
	output := inbox.last(t).Output
	if !reflect.DeepEqual(output.Printed, recorder.Printed()) || output.State != state || output.Reason != "" {
		t.Fatalf("the output is %+v, want %q in the state %d", output, want, state)
	}
}

func TestAnOutputIsReadToItsEndAndOnlyWhileThePersonLooks(t *testing.T) {
	const running, failedRun = tsunev1.RunState_RUN_STATE_RUNNING, tsunev1.RunState_RUN_STATE_FAILED
	readsAStep(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.prints(running, "one\n", "two\n", "thr")
		inbox.looks("r_1", "check")
		time.Sleep(time.Second)
		requireOutput(t, inbox, "one\ntwo\nthr", tui.OutputGoesOn)
		plane.prints(running, "ee\n")
		time.Sleep(2 * time.Second)
		requireOutput(t, inbox, "one\ntwo\nthree\n", tui.OutputGoesOn)
		inbox.looks("", "")
		time.Sleep(time.Second)
		before := plane.outputsRead()
		plane.prints(failedRun, "four\n")
		time.Sleep(5 * time.Minute)
		if after := plane.outputsRead(); after != before {
			t.Errorf("%d reads come after the person left", after-before)
		}
		inbox.looks("r_1", "check")
		time.Sleep(5 * time.Minute)
		requireOutput(t, inbox, "one\ntwo\nthree\nfour\n", tui.OutputComplete)
		if after := plane.outputsRead(); after != before+1 {
			t.Errorf("the rest needs %d reads, want 1", after-before)
		}
	})
}

func TestAReadOfAnOutputThatHangsOrFailsStopsNothingElse(t *testing.T) {
	readsAStep(t, func(t *testing.T, plane *inboxPlane, inbox *follows) {
		plane.set(func() { plane.outputs.takes = time.Hour })
		inbox.looks("r_1", "check")
		time.Sleep(10 * time.Second)
		plane.set(func() { plane.jobs = []*tsunev1.Job{waitingJob("j_1", "two")} })
		plane.says("j_1")
		time.Sleep(3 * time.Second)
		requireUpToDate(t, inbox.last(t), "two")
		plane.set(func() {
			plane.outputs.takes, plane.outputs.refuses = 0, connect.NewError(connect.CodeUnavailable, errors.New("a break"))
		})
		inbox.looks("r_1", "checkout")
		time.Sleep(time.Second)
		if output := inbox.last(t).Output; output.Step != "checkout" || !strings.Contains(output.Reason, "a break") || output.Ended {
			t.Errorf("after a read that hangs, the output is %+v", output)
		}
		time.Sleep(time.Minute)
		if reads := plane.outputsRead(); reads > 9 {
			t.Errorf("a server with a problem gets %d reads in a minute", reads)
		}
	})
}
