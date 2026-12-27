//go:build darwin || linux

package main

import (
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/LeonBerner/tsune/api/tsune/revision"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
)

func serveGate(t *testing.T) (decisions *atomic.Int32, url string) {
	t.Helper()
	const job, run = "j_load", "r_load"
	gate := &tsunev1.Job{
		Id: job, Title: "Load the config", Repository: "harbor/api", State: tsunev1.JobState_JOB_STATE_WAITING, Group: tsunev1.JobGroup_JOB_GROUP_NEEDS_PERSON,
		Gate: &tsunev1.Gate{Step: "approve-spec", Message: "Read the change.", RunId: run},
	}
	answers := map[string]proto.Message{
		tsunev1connect.JobServiceListJobsProcedure:      &tsunev1.ListJobsResponse{Jobs: []*tsunev1.Job{gate}, Total: 1, Limit: 200, Counts: &tsunev1.JobCounts{NeedsPerson: 1}},
		tsunev1connect.JobServiceGetJobProcedure:        &tsunev1.GetJobResponse{Job: gate},
		tsunev1connect.JobServiceGetGateChangeProcedure: &tsunev1.GetGateChangeResponse{RunId: run},
		tsunev1connect.JobServiceApproveGateProcedure:   &tsunev1.ApproveGateResponse{Job: gate},
	}
	decisions = &atomic.Int32{}
	return decisions, serveCommands(t, revision.Client(), func(w http.ResponseWriter, r *http.Request) {
		procedure := strings.TrimPrefix(r.URL.Path, "/api")
		if procedure == tsunev1connect.JobServiceApproveGateProcedure {
			decisions.Add(1)
		}
		if answer := answers[procedure]; answer != nil {
			answerWith(t, w, answer)
			return
		}
		serveQuietly(w, r)
	})
}

func (p *programInShell) wantOnScreen(t *testing.T, text string, from int) {
	t.Helper()
	wantSoon(t, text, p.Seen, func() bool { return shows(p.Bytes()[from:], text) })
}

func TestAYesDirectlyAfterFgSendsNothing(t *testing.T) {
	const question, quiet = "Approve the gate of j_load?", 400 * time.Millisecond
	helper, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	decisions, url := serveGate(t)
	program := startInShell(t, `"$HELPER" -test.run '^TestAsAShellHelper$' `, url, "HELPER="+helper)
	program.wantOnScreen(t, "enter the whole question", 0)
	program.Type(t, "\r")
	program.wantOnScreen(t, "a approve", 0)
	program.Type(t, "a")
	program.wantOnScreen(t, question, 0)
	time.Sleep(quiet)
	program.Type(t, "\x1a")
	wantSoon(t, "the shell", program.Seen, func() bool { return strings.Contains(program.Bytes(), paused) })
	time.Sleep(quiet)
	program.Type(t, "\ny")
	program.wantOnScreen(t, question, strings.Index(program.Bytes(), paused)+len(paused))
	time.Sleep(quiet)
	if sent := decisions.Load(); sent != 0 {
		t.Fatalf("a yes from before the return sends %d answers", sent)
	}
	program.Type(t, "y")
	wantSoon(t, "the answer", program.Seen, func() bool { return decisions.Load() == 1 })
}
