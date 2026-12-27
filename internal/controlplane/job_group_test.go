package controlplane_test

import (
	"fmt"
	"slices"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/step/contract"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	needsPerson = tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON
	groupFailed = tsunev1.JobGroup_JOB_GROUP_FAILED
	working     = tsunev1.JobGroup_JOB_GROUP_WORKING
	ended       = tsunev1.JobGroup_JOB_GROUP_ENDED
)

func groupFor(job *tsunev1.Job) tsunev1.JobGroup {
	switch job.State {
	case tsunev1.JobState_JOB_STATE_QUEUED, tsunev1.JobState_JOB_STATE_RUNNING:
		return working
	case tsunev1.JobState_JOB_STATE_WAITING:
		return needsPerson
	case tsunev1.JobState_JOB_STATE_PR_READY:
		if job.PullRequest.GetWaitsForChecks() {
			return working
		}
		return needsPerson
	case tsunev1.JobState_JOB_STATE_DONE, tsunev1.JobState_JOB_STATE_CANCELLED:
		return ended
	}
	return groupFailed
}

type groupedJobs struct {
	*place
	groups map[string]tsunev1.JobGroup
}

func (at groupedJobs) judged(t *testing.T, key string, number int, decision string) *tsunev1.Job {
	t.Helper()
	job := at.start(t, key, "merging")
	at.setPR(job, forge.PR{Number: number})
	at.runner.Complete(t, at.runner.Next(t).RunID, planetest.Succeeded("Opened a pull request."))
	run := at.runner.Next(t)
	if run.JobID != job.Id || run.HeadSHA == "" {
		t.Fatalf("run = %+v, want the merge gate's of job %s", run, job.Id)
	}
	completion := planetest.Succeeded("Judged.")
	completion.Ship = &runnerv1.Ship{Verdict: runnerv1.ReviewAccepted, MergeGateDecision: decision, MergeGateRisk: contract.RiskLow, MergeGateReason: "A typo.", Head: run.HeadSHA}
	at.runner.Complete(t, run.RunID, completion)
	return at.WaitForState(t, job.Id, tsunev1.JobState_JOB_STATE_PR_READY).Job
}

func newGroupedJobs(t *testing.T) groupedJobs {
	t.Helper()
	at := groupedJobs{newPlace(t, planetest.Repository), map[string]tsunev1.JobGroup{}}
	at.GitHub.SetChecks([]map[string]string{{"name": "test", "bucket": "pending"}})
	expect := func(job *tsunev1.Job, state tsunev1.JobState, group tsunev1.JobGroup) {
		t.Helper()
		at.WaitForState(t, job.Id, state)
		at.groups[job.Id] = group
	}

	failed, _ := at.failed(t)
	expect(failed, tsunev1.JobState_JOB_STATE_FAILED, groupFailed)
	expect(at.waiting(t), tsunev1.JobState_JOB_STATE_WAITING, needsPerson)
	expect(at.changed(t, false), tsunev1.JobState_JOB_STATE_DONE, ended)

	held := at.judged(t, "held", 7, "human_review")
	expect(held, tsunev1.JobState_JOB_STATE_PR_READY, needsPerson)
	checked := at.judged(t, "checked", 8, contract.GateApprove)
	if held.PullRequest.GetWaitsForChecks() || !checked.PullRequest.GetWaitsForChecks() {
		t.Fatalf("held = %v, checked = %v, want only the second to wait for its checks", held.PullRequest, checked.PullRequest)
	}
	expect(checked, tsunev1.JobState_JOB_STATE_PR_READY, working)

	cancelled := at.start(t, "cancelled", "default")
	if _, err := cancel(t, at.Plane, cancelled.Id); err != nil {
		t.Fatal(err)
	}
	expect(cancelled, tsunev1.JobState_JOB_STATE_CANCELLED, ended)

	running := at.start(t, "still running", "default")
	at.runner.Next(t)
	expect(running, tsunev1.JobState_JOB_STATE_RUNNING, working)
	expect(at.start(t, "queued", "default"), tsunev1.JobState_JOB_STATE_QUEUED, working)
	return at
}

func TestAJobHasOneGroupAndOneTimeInEachView(t *testing.T) {
	at := newGroupedJobs(t)
	t.Run("the group on the page, in the list and on the board", func(t *testing.T) {
		for id, want := range at.groups {
			if job := at.Job(t, id).Job; job.Group != want {
				t.Errorf("the page of a job that is %s says %s, want %s", job.State, job.Group, want)
			}
		}
		for where, request := range map[string]*tsunev1.ListJobsRequest{"list": {}, "board": board()} {
			list := listed(t, at.Plane, request)
			if len(list.Jobs) != len(at.groups) {
				t.Fatalf("the %s has %d jobs, want %d", where, len(list.Jobs), len(at.groups))
			}
			for _, job := range list.Jobs {
				if want := at.groups[job.Id]; job.Group != want {
					t.Errorf("the %s has a job that is %s in %s, want %s", where, job.State, job.Group, want)
				}
			}
			if list.Counts.NeedsPerson != 2 {
				t.Errorf("the %s counts %d jobs that need a person, want the one at a gate and the one that is held", where, list.Counts.NeedsPerson)
			}
			if list.Counts.Done != 3 {
				t.Errorf("the %s counts %d done jobs, want the done one and both with a pull request, as before", where, list.Counts.Done)
			}
		}
	})
	t.Run("the group on each page of the list", func(t *testing.T) {
		var found []string
		for offset := int32(0); ; offset += 3 {
			page := listed(t, at.Plane, &tsunev1.ListJobsRequest{Limit: 3, Offset: offset})
			for _, job := range page.Jobs {
				found = append(found, job.Id)
				if want := at.groups[job.Id]; job.Group != want {
					t.Errorf("the page from %d has a job that is %s in %s, want %s", offset, job.State, job.Group, want)
				}
			}
			if page.Counts.NeedsPerson != 2 {
				t.Errorf("the page from %d counts %d jobs that need a person, want 2 on each page", offset, page.Counts.NeedsPerson)
			}
			if !page.HasMore {
				break
			}
		}
		slices.Sort(found)
		if found = slices.Compact(found); len(found) != len(at.groups) {
			t.Errorf("the pages have %d jobs, want %d", len(found), len(at.groups))
		}
		onlyDone := listed(t, at.Plane, &tsunev1.ListJobsRequest{States: []tsunev1.JobState{tsunev1.JobState_JOB_STATE_DONE}})
		if len(onlyDone.Jobs) != 1 || onlyDone.Counts.NeedsPerson != 2 {
			t.Errorf("the list of done jobs has %d jobs and counts %d that need a person, want 1 and 2, because a filter by state does not change the counts", len(onlyDone.Jobs), onlyDone.Counts.NeedsPerson)
		}
	})
	t.Run("the time that a job waits since", func(t *testing.T) {
		pages := map[string]*timestamppb.Timestamp{}
		for id, group := range at.groups {
			job := at.Job(t, id).Job
			pages[id] = job.WaitingSince
			if want := waitsSince(job); !sameTime(job.WaitingSince, want) {
				t.Errorf("the page of a job that is %s says %v, want %v", job.State, job.WaitingSince, want)
			}
			if waits := group == needsPerson || group == groupFailed; (job.WaitingSince != nil) != waits {
				t.Errorf("the page of a job that is %s, in %s, says %v, want a time = %v", job.State, group, job.WaitingSince, waits)
			}
		}
		for where, request := range map[string]*tsunev1.ListJobsRequest{"list": {}, "board": board(), "inbox": {View: tsunev1.JobListView_JOB_LIST_VIEW_INBOX}} {
			for _, job := range listed(t, at.Plane, request).Jobs {
				if !sameTime(job.WaitingSince, pages[job.Id]) {
					t.Errorf("the %s says that a job that is %s waits since %v, and its page says %v", where, job.State, job.WaitingSince, pages[job.Id])
				}
			}
		}
	})
	t.Run("the inbox", func(t *testing.T) {
		list, ids := inboxOf(t, at.Operator, &tsunev1.ListJobsRequest{})
		var groups []tsunev1.JobGroup
		for _, job := range list.Jobs {
			groups = append(groups, job.Group)
			if want := at.groups[job.Id]; job.Group != want {
				t.Errorf("job %s, which is %s, is in %s, want %s", job.Id, job.State, job.Group, want)
			}
		}
		if want := []tsunev1.JobGroup{needsPerson, needsPerson, groupFailed}; !slices.Equal(groups, want) {
			t.Fatalf("the inbox has the groups %v, want %v", groups, want)
		}
		if list.Jobs[0].State != tsunev1.JobState_JOB_STATE_WAITING || list.Jobs[1].State != tsunev1.JobState_JOB_STATE_PR_READY {
			t.Errorf("the inbox starts with %s and %s, want the gate, which waits longer, and then the held pull request", list.Jobs[0].State, list.Jobs[1].State)
		}
		if list.Total != 3 || list.HasMore || list.Limit != 200 || list.DoneTotal != nil || list.DoneLimit != nil {
			t.Errorf("total=%d has_more=%v limit=%d done_total=%v done_limit=%v, want 3 jobs, no more, and nothing of the board", list.Total, list.HasMore, list.Limit, list.DoneTotal, list.DoneLimit)
		}
		if all := listed(t, at.Plane, &tsunev1.ListJobsRequest{}); !proto.Equal(list.Counts, all.Counts) || !slices.Equal(list.Sources, all.Sources) {
			t.Errorf("counts = %v from %q, want those of the list, %v from %q", list.Counts, list.Sources, all.Counts, all.Sources)
		}

		first, firstIDs := inboxOf(t, at.Operator, &tsunev1.ListJobsRequest{Limit: 2})
		rest, restIDs := inboxOf(t, at.Operator, &tsunev1.ListJobsRequest{Limit: 2, Offset: 2})
		if !first.HasMore || first.Total != 3 || rest.HasMore || rest.Offset != 2 || !slices.Equal(slices.Concat(firstIDs, restIDs), ids) {
			t.Errorf("the pages are %v (has_more=%v) and %v (has_more=%v), want %v in two pages", firstIDs, first.HasMore, restIDs, rest.HasMore, ids)
		}
		if _, waiting := inboxOf(t, at.Operator, &tsunev1.ListJobsRequest{States: []tsunev1.JobState{tsunev1.JobState_JOB_STATE_WAITING}}); !slices.Equal(waiting, ids[:1]) {
			t.Errorf("the waiting jobs of the inbox are %v, want %v", waiting, ids[:1])
		}
	})
}

func TestAPersonIsNotToldThatAJobTheyMayNotReadNeedsAPerson(t *testing.T) {
	p := newTwoReposWith(t, planetest.Pipelines(gated()))
	runner := p.NewRunner(t, "runner-1")
	repositories := map[string]string{}
	for range 2 {
		run := runner.Next(t)
		runner.Complete(t, run.RunID, pausedAtTheSpec("Go?"))
		repositories[run.JobID] = p.WaitForState(t, run.JobID, tsunev1.JobState_JOB_STATE_WAITING).Job.Repository
	}
	if repositories[p.open.Id] != planetest.Repository || repositories[p.secret.Id] != secretRepo {
		t.Fatalf("jobs = %v, want one that waits in each repository", repositories)
	}
	for _, view := range []tsunev1.JobListView{tsunev1.JobListView_JOB_LIST_VIEW_LIST, tsunev1.JobListView_JOB_LIST_VIEW_BOARD} {
		for name, test := range map[string]struct {
			by         *planetest.Client
			repository string
			want       []string
		}{
			"the operator":                       {p.Operator, "", []string{p.open.Id, p.secret.Id}},
			"the member":                         {p.dev, "", []string{p.open.Id}},
			"the member in the other repository": {p.dev, secretRepo, nil},
		} {
			t.Run(fmt.Sprintf("%s, %s", name, view), func(t *testing.T) {
				list := planetest.Must(t, test.by.Jobs.ListJobs, &tsunev1.ListJobsRequest{View: view, Repository: test.repository})
				var asking []string
				for _, job := range list.Jobs {
					if job.Group == needsPerson {
						asking = append(asking, job.Id)
					}
				}
				slices.Sort(asking)
				slices.Sort(test.want)
				if !slices.Equal(asking, test.want) {
					t.Errorf("the jobs that need a person are %v, want %v", asking, test.want)
				}
				if int(list.Counts.NeedsPerson) != len(test.want) {
					t.Errorf("the count is %d, want %d", list.Counts.NeedsPerson, len(test.want))
				}
			})
		}
	}
}

func TestTsuneGoesOnWithAnEvalJobThatHasAPullRequest(t *testing.T) {
	at := newPlace(t, planetest.Repository)
	at.eval(t, at.changed(t, true), "One.")
	fromEvals := func(request *tsunev1.ListJobsRequest) *tsunev1.ListJobsResponse {
		request.Source = "eval"
		return listed(t, at.Plane, request)
	}
	replays := fromEvals(&tsunev1.ListJobsRequest{}).Jobs
	if len(replays) != 1 {
		t.Fatalf("the eval has %d jobs, want 1", len(replays))
	}
	replay := replays[0]
	at.setPR(replay, forge.PR{Number: 9})
	at.GitHub.FailOn("comment", "gh: Server Error (HTTP 502)")
	at.runner.Complete(t, at.runner.Next(t).RunID, planetest.Succeeded("Opened a pull request."))
	at.WaitForState(t, replay.Id, tsunev1.JobState_JOB_STATE_PR_READY)

	if job := at.Job(t, replay.Id).Job; job.Group != working {
		t.Errorf("the page of an eval job that is %s says %s, want %s", job.State, job.Group, working)
	} else if job.WaitingSince != nil {
		t.Errorf("the page of an eval job that is %s says that it waits since %v, want no time", job.State, job.WaitingSince)
	}
	for where, request := range map[string]*tsunev1.ListJobsRequest{"list": {}, "board": board()} {
		list := fromEvals(request)
		if len(list.Jobs) != 1 || list.Jobs[0].Group != working {
			t.Errorf("the %s has %v, want the eval job in %s", where, list.Jobs, working)
		} else if list.Jobs[0].WaitingSince != nil {
			t.Errorf("the %s says that the eval job waits since %v, want no time", where, list.Jobs[0].WaitingSince)
		}
		if list.Counts.NeedsPerson != 0 {
			t.Errorf("the %s counts %d jobs that need a person, want none", where, list.Counts.NeedsPerson)
		}
	}
	if inbox, ids := inboxOf(t, at.Operator, &tsunev1.ListJobsRequest{}); len(ids) != 0 || inbox.Counts.NeedsPerson != 0 {
		t.Errorf("the inbox has %v and counts %d, want nothing", ids, inbox.Counts.NeedsPerson)
	}
}
