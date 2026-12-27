package cli

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func TestTheGroupOfAJobDecidesTheExitCodeOfAWait(t *testing.T) {
	for _, test := range []struct {
		state tsunev1.JobState
		group tsunev1.JobGroup
		want  error
	}{
		{stateDone, inEnded, nil},
		{stateCancelled, inEnded, endedBadly},
		{stateFailed, inEnded, endedBadly},
		{42, inFailed, endedBadly},
		{stateFailed, inNeedsPerson, needsPerson},
		{stateFailed, 9, needsPerson},
	} {
		if got := codeOf(&tsunev1.Job{State: test.state, Group: test.group}); got != test.want {
			t.Errorf("%s in %s gives %v, want %v", test.state, test.group, got, test.want)
		}
	}
}

func TestATimeoutEndsAWaitWhoseLinesNobodyReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		useInMemory(t, newWaitedPlane(worksAt("implement")).handler())
		stderr, reader := net.Pipe()
		defer reader.Close()
		defer stderr.Close()
		began := time.Now()
		code := Execute(patientContext(t, time.Hour), jobArgs(watchedServer.url, "wait", jobID, "--timeout", "20s"), strings.NewReader(""), io.Discard, stderr, "test")
		if took := time.Since(began); code != 124 || took > 25*time.Second {
			t.Errorf("exit code = %d after %s, want 124 after about 20s", code, took)
		}
		synctest.Wait()
	})
}

func TestOutputThatGoesOnDoesNotBlockTheEndOfAWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenRead = func(context.Context, int) error {
			time.Sleep(600 * time.Millisecond)
			return nil
		}
		stops := make(chan struct{})
		defer close(stops)
		got := plane.waits(t, func() {
			time.Sleep(10 * time.Second)
			plane.becomes(atAGate())
			go func() {
				for {
					select {
					case <-stops:
						return
					case <-time.After(100 * time.Millisecond):
						plane.set(func() { plane.tellLocked(&tsunev1.WatchJobResponse{Seq: plane.seq, RunId: lastRun}) })
					}
				}
			}()
		})
		got.requireEnd(t, 8, soon)
	})
}

func TestAWaitWithNoStreamReadsTheJobAboutOnceAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newWaitedPlane(worksAt("implement"))
		plane.whenWatched = func(context.Context, int) error {
			return connect.NewError(connect.CodeUnavailable, errors.New("no streams here"))
		}
		plane.waits(t, func() {
			time.Sleep(time.Hour)
			if reads := plane.readCount(); reads < 30 || reads > 65 {
				t.Errorf("the command read the job %d times in an hour, want about once a minute", reads)
			}
			plane.becomes(isDone())
		}).requireEnd(t, 0, regularly)
	})
}

func TestATimeHasNoZeroParts(t *testing.T) {
	for length, want := range map[time.Duration]string{20 * time.Second: "20s", 30 * time.Minute: "30m", 2 * time.Hour: "2h", 90 * time.Second: "1m30s", 90 * time.Minute: "1h30m", time.Hour + time.Second: "1h0m1s"} {
		if got := shortTime(length); got != want {
			t.Errorf("%s is %q, want %q", length, got, want)
		}
	}
}
