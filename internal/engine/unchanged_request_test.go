package engine_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

var update = flag.Bool("update", false, "rewrite testdata/requests.golden from the requests of a job with no repository files")

const requestsGolden = "testdata/requests.golden"

func TestAJobThatTakesNothingFromItsRepositoryGetsTheSameRequests(t *testing.T) {
	if *update {
		if err := os.WriteFile(requestsGolden, requestsOf(t, nil), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(requestsGolden)
	if err != nil {
		t.Fatal(err)
	}
	for name, files := range map[string]map[string]string{
		"no files":                nil,
		"an empty folder":         {},
		"files that no step uses": {"agents/publish.md": agentText("codex", "No work step names it."), "skills/deploy/SKILL.md": strings.Replace(skillText("Unused."), "testing", "deploy", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			got := requestsOf(t, files)
			if bytes.Equal(got, golden) {
				return
			}
			want := strings.Split(string(golden), "\n")
			for i, line := range strings.Split(string(got), "\n") {
				if i >= len(want) || line != want[i] {
					t.Fatalf("line %d of the requests is\n%s\nand not that of %s", i+1, line, requestsGolden)
				}
			}
			t.Fatalf("the requests are shorter than %s", requestsGolden)
		})
	}
}

func requestsOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var all bytes.Buffer
	keep := func(name string, request *runnerv1.RunRequest) {
		body, err := json.MarshalIndent(request, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		for id, stable := range map[string]string{request.RunID: "RUN", request.JobID: "JOB"} {
			if id != "" {
				text = strings.ReplaceAll(text, id, stable)
			}
		}
		if request.Checkpoint != nil {
			text = strings.ReplaceAll(text, request.Checkpoint.HeadSHA, "SAVED")
		}
		all.WriteString("# " + name + "\n" + text + "\n")
	}
	start := func(options contract.AgentOptions) (*engine.Engine, record.Job) {
		e := personEngine(t, "budget: {usd: 5}\ntimeout: 2h\n"+workPipeline)
		now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
		clockAt(e, &now)
		job := newJob(t, e, record.NewJob{AgentOptions: options})
		if files != nil {
			job = takeFiles(t, e, job, files)
		}
		return e, job
	}

	e, job := start(contract.AgentOptions{})
	pull := judgedPull(e)
	first := assignRun(t, e)
	keep("the first run", first)
	waitsAt(t, e, first, "approve")
	approve(t, e, job)
	resumed := assignRun(t, e)
	keep("the run after the gate", resumed)
	branchAt(e, job, pull.PR.HeadSHA)
	completion := succeed(runnerv1.OutcomeNoChange, "Opened a pull request.")
	completion.Change = changeEndedAt(t, pull.PR.HeadSHA)
	complete(t, e, resumed.RunID, completion)
	keep("the merge gate run", assignRun(t, e))

	e, _ = start(contract.AgentOptions{Harness: "codex", Model: "gpt-5", Effort: "high"})
	keep("a job with options", assignRun(t, e))
	return all.Bytes()
}
