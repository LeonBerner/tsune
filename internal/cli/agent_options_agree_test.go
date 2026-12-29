package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

func (t turn) options() contract.AgentOptions {
	options := contract.AgentOptions{Harness: t.Program}
	arguments := strings.Split(t.Arguments, "\n")
	for i, argument := range arguments[:len(arguments)-1] {
		switch argument {
		case "--model":
			options.Model = arguments[i+1]
		case "--effort":
			options.Effort = arguments[i+1]
		case "--advisor":
			options.Advisor = arguments[i+1]
		case "-c":
			options.Effort = strings.TrimPrefix(arguments[i+1], "model_reasoning_effort=")
		}
	}
	return options
}

func jobRequest(person *factory.Factory, job factory.JobFactory, start contract.AgentOptions) runnerv1.RunRequest {
	pipeline := job.Pipeline.WithAgentOptions(start)
	steps := slices.Clone(pipeline.Steps)
	for i := range steps {
		steps[i] = pipeline.EffectiveStep(steps[i])
	}
	request := personRun("claude")
	request.Budget, request.Steps, request.Files = nil, steps, person.FilesFor(pipeline)
	request.RepositoryWork = &runnerv1.RepositoryWork{Steps: pipeline.Work, Files: map[string][]byte{}}
	for file, body := range job.Files {
		request.RepositoryWork.Files[file] = []byte(body)
	}
	return request
}

func TestTheControlPlaneAndTheRunnerComeToTheSameOptionsOfAnAgent(t *testing.T) {
	const plain = "---\nharness: claude\n---\nBuild.\n"
	const full = "---\nharness: claude\nmodel: opus\neffort: high\nadvisor: fable\n---\nBuild.\n"
	for _, ofStep := range []string{"", "harness: claude", "harness: codex", "harness: codex\n    model: gpt-5.2-codex", "model: haiku", "effort: low"} {
		t.Run(ofStep, func(t *testing.T) {
			t.Parallel()
			runs := newRecordedRuns(t)
			for _, each := range []struct{ top, file string }{{"", full}, {"model: sonnet\neffort: low\nadvisor: opus\n", plain}} {
				folder := t.TempDir()
				steps := "steps:\n  - name: implement\n    agent: build\n    " + ofStep + "\n"
				writeFiles(t, folder, map[string]string{
					"agents/build.md":     each.file,
					"pipelines/ours.yaml": "description: Ours.\n" + each.top + "work: [implement]\n" + steps,
				})
				person, err := factory.Load(folder)
				if err != nil {
					t.Fatal(err)
				}
				for _, start := range []contract.AgentOptions{{}, {Harness: "claude"}, {Harness: "codex"}, {Model: "sonnet"}, {Harness: "claude", Effort: "low"}} {
					for place, files := range map[string]map[string]string{
						"the person":                             nil,
						"the person in a step of the repository": {"pipelines/ours.yaml": steps},
						"the repository":                         {"agents/build.md": each.file},
					} {
						ofRepository := files["agents/build.md"] != ""
						job, err := person.WithRepositoryFiles("ours", files)
						if err != nil {
							t.Fatal(err)
						}
						request := jobRequest(person, job, start)
						want := request.Steps[0].AgentOptions
						if !ofRepository {
							want = contract.AgentOptions(person.StepAgents(request.Steps[0])[0].ReportedOptions)
						}
						name := fmt.Sprintf("the agent file of %s, the pipeline with %q, the step with %q and the job with %+v", place, each.top, ofStep, start)
						if ofRepository && ofStep == "harness: codex" && start == (contract.AgentOptions{Harness: "claude"}) && want != start {
							t.Errorf("%s: the control plane comes to %+v, want no model", name, want)
						}
						whole := job.Pipeline.WithAgentOptions(start)
						if shown := contract.AgentOptions(job.StepAgents(whole, whole.Steps[0])[0].ReportedOptions); shown != want {
							t.Errorf("%s: the page of the job shows %+v, and the control plane says %+v", name, shown, want)
						}
						completion, turns := runs.run(t, request)
						if len(turns) != 1 {
							t.Errorf("%s: %d agents ran: %+v", name, len(turns), completion)
						} else if got := turns[0].options(); got != want {
							t.Errorf("%s: the agent ran with %+v, and the control plane says %+v", name, got, want)
						}
					}
				}
			}
		})
	}
}
