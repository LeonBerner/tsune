package cli

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func (p *inboxPlane) watched(t *testing.T, during func(), more ...string) endedWait {
	t.Helper()
	runs := &waitedPlane{}
	args := slices.Concat([]string{"watch", "--url", watchedServer.url, "--token", secretToken}, more)
	return runs.waitsOn(t, p.handler(), func() {
		during()
		time.Sleep(2 * time.Second)
		runs.interrupt()
	}, args...)
}

func boardOf(groups ...tsunev1.JobGroup) (jobs []*tsunev1.Job) {
	for i, group := range groups {
		state := map[tsunev1.JobGroup]tsunev1.JobState{inNeedsPerson: stateWaiting, inFailed: stateFailed, inWorking: stateRunning}[group]
		jobs = append(jobs, jobIn([]string{jobID, otherJob, "j_00ddba11deadbeef"}[i], state, group).Job)
	}
	return jobs
}

func TestAWatchPrintsTheGroupsAgainOnlyAfterAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newInboxPlane(boardOf(inWorking, inFailed, inNeedsPerson)...)
		got := plane.watched(t, func() {
			time.Sleep(10 * time.Minute)
			plane.says(jobID)
			time.Sleep(time.Minute)
			plane.goesDown()
			time.Sleep(time.Minute)
			plane.set(func() { plane.jobs, plane.down = nil, false })
			time.Sleep(time.Minute)
		})
		if got.code != 130 {
			t.Errorf("exit code = %d, want 130; stderr = %q", got.code, got.stderr)
		}
		lists := strings.Split(got.stdout, "\n\n")
		if len(lists) != 2 || !strings.HasPrefix(lists[1], "needs-person: 0, failed: 0, working: 0") {
			t.Fatalf("stdout = %q, want the three jobs one time, and then that there is none", got.stdout)
		}
		var ids []string
		for line := range strings.Lines(lists[0]) {
			ids = append(ids, strings.Fields(line)[0])
		}
		if want := []string{"needs-person:", "ID", "j_00ddba11deadbeef", otherJob, jobID}; !slices.Equal(ids, want) {
			t.Errorf("the lines start with %q, want %q: the size of each group, and then the jobs in the order of the groups", ids, want)
		}
		if lines := strings.Split(got.stderr, "\n"); len(lines) != 4 || !strings.HasPrefix(lines[0], "watch: "+isLostNow) || lines[1] != "watch: "+isBackAgain {
			t.Errorf("stderr = %q, want that the connection was lost and is back", got.stderr)
		}
	})
}

func TestAWatchAsksTheServerAtMostOnceEachSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newInboxPlane(boardOf(inWorking)...)
		got := plane.watched(t, func() {
			for i := range 200 {
				plane.set(func() {
					plane.jobs = boardOf(inWorking)
					plane.jobs[0].Title = strings.Repeat("x", i+1)
				})
				plane.says(jobID, otherJob)
				time.Sleep(50 * time.Millisecond)
			}
		}, "--json")
		reads := plane.readTimes()
		for i := 1; i < len(reads); i++ {
			if gap := reads[i].Sub(reads[i-1]); gap < time.Second {
				t.Errorf("read %d comes %s after the one before it, want 1s or more", i+1, gap)
			}
		}
		lines := strings.Split(strings.TrimSuffix(got.stdout, "\n"), "\n")
		if len(lines) < 5 || !strings.Contains(lines[len(lines)-1], `"`+strings.Repeat("x", 200)+`"`) {
			t.Errorf("stdout has %d lines and ends with %q, want a line for each second and the last title", len(lines), lines[len(lines)-1])
		}
	})
}

func TestAnAnswerThatCannotBeWrittenEndsAWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		plane := newInboxPlane(boardOf(inWorking)...)
		useInMemory(t, plane.handler())
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		stdout, ended := &closesAfterOneWrite{}, make(chan int, 1)
		var stderr bytes.Buffer
		go func() {
			ended <- Execute(ctx, []string{"watch", "--url", watchedServer.url, "--token", secretToken}, strings.NewReader(""), stdout, &stderr, "test")
		}()
		time.Sleep(time.Minute)
		plane.set(func() { plane.jobs = nil })
		plane.says(jobID)
		start := time.Now()
		if code := <-ended; code != 1 || time.Since(start) > soon || !strings.HasPrefix(stderr.String(), "tsune: write the answer: the reader is gone") {
			t.Errorf("exit code = %d after %s, stderr = %q; want 1 at once and the reason", code, time.Since(start), stderr.String())
		}
	})
}

type closesAfterOneWrite struct{ used bool }

func (c *closesAfterOneWrite) Write(text []byte) (int, error) {
	if c.used {
		return brokenPipe{}.Write(text)
	}
	c.used = true
	return len(text), nil
}

func TestOneLookHasEachFailedJobOrTheirNumberAndNoJobThatEndedWell(t *testing.T) {
	plane := &jobsPlane{jobs: []*tsunev1.GetJobResponse{jobIn(jobID, stateRunning, inWorking), jobIn(otherJob, stateDone, inEnded)}}
	for i := range 25 {
		plane.jobs = append(plane.jobs, jobIn(fmt.Sprintf("j_%016x", i), stateFailed, inFailed))
	}
	got := requireAnswer(t, runCommand(t, "watch", "--once", "--url", plane.serve(t).URL, "--token", secretToken))
	if !strings.HasPrefix(got, "needs-person: 0, failed: 20 of 25, working: 1\n") || strings.Count(got, "\n") != 23 || strings.Contains(got, otherJob) {
		t.Errorf("stdout = %q, want the working job, the newest 20 failed ones and their number", got)
	}
}
