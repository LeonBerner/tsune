package cli

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

func (p *inboxPlane) boardsRead() (count int) {
	p.set(func() {
		for _, view := range p.views {
			if view == tsunev1.JobListView_JOB_LIST_VIEW_BOARD {
				count++
			}
		}
	})
	return count
}

func requireJobs(t *testing.T, inbox *follows, titles ...string) {
	t.Helper()
	var got []string
	jobs := inbox.last(t).Jobs
	for _, job := range jobs.List.GetJobs() {
		got = append(got, job.Title)
	}
	if !slices.Equal(got, titles) || jobs.Reason != "" {
		t.Fatalf("the other lists have %q with the reason %q, want %q", got, jobs.Reason, titles)
	}
}

func TestTheOtherListsFollowTheServerOnlyWhileThePersonLooks(t *testing.T) {
	plane := newInboxPlane(waitingJob("j_1", "one"))
	onAFakeClock(t, plane, secretToken, func(t *testing.T, inbox *follows) {
		time.Sleep(5 * time.Minute)
		if plane.boardsRead() != 0 {
			t.Fatal("the port reads the other lists before the person asks for them")
		}
		inbox.browses(true)
		time.Sleep(time.Second)
		requireJobs(t, inbox, "one")
		plane.set(func() { plane.jobs = []*tsunev1.Job{waitingJob("j_1", "two")} })
		plane.says("j_1")
		time.Sleep(2 * time.Second)
		requireJobs(t, inbox, "two")
		plane.set(func() { plane.refuses = connect.NewError(connect.CodeUnavailable, errors.New("a break")) })
		plane.says("j_1")
		time.Sleep(2 * time.Second)
		if jobs := inbox.last(t).Jobs; !strings.Contains(jobs.Reason, "a break") || len(jobs.List.GetJobs()) != 1 {
			t.Errorf("after a read that fails, the other lists are %+v", jobs)
		}
		plane.set(func() { plane.refuses = nil })
		time.Sleep(time.Minute)
		requireJobs(t, inbox, "two")
		plane.goesDown()
		time.Sleep(10 * time.Minute)
		requireJobs(t, inbox, "two")
		plane.set(func() { plane.down, plane.jobs = false, []*tsunev1.Job{waitingJob("j_1", "three")} })
		for before := plane.connections; plane.locked(func() bool { return plane.connections == before }); {
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(time.Second)
		requireJobs(t, inbox, "three")
		hold := make(chan struct{})
		plane.set(func() { plane.hold = hold })
		plane.says("j_1")
		time.Sleep(2 * time.Second)
		inbox.browses(false)
		time.Sleep(time.Second)
		plane.set(func() { plane.hold = nil })
		close(hold)
		before := plane.boardsRead()
		plane.says("j_1")
		time.Sleep(5 * time.Minute)
		if after := plane.boardsRead(); after != before {
			t.Errorf("%d reads come after the person left", after-before)
		}
	})
}
