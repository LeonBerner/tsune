package e2e

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobs"
)

const template = "../../templates/playbooks"

func addPlaybooks(t *testing.T, directory string) {
	t.Helper()
	if err := filepath.WalkDir(template, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		if err == nil {
			writeFile(t, filepath.Join(directory, strings.TrimPrefix(path, template)), string(body), 0o600)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func templateText(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(template, path))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(body))
}

func TestAJobWithThePlaybooksFollowsTheCoreSkillAndInsightsCountsItsTokens(t *testing.T) {
	s := startWith(t, options{claude: claudeScript, factory: addPlaybooks})
	created := s.createPromptJob(t, "linear:ENG-1", "default", "Add a thing")
	s.waitForState(t, created.Id, jobs.Done)

	router := templateText(t, "skills/core/SKILL.md")
	if args := s.read(t, "args"); !strings.Contains(args, router) || !strings.Contains(args, "follow the core skill") {
		t.Errorf("the agent did not get the core skill:\n%s", args)
	}
	if playbook := s.read(t, "skills/core/playbooks/feature.md"); strings.TrimSpace(playbook) != templateText(t, "skills/core/playbooks/feature.md") {
		t.Errorf("the agent can open this playbook:\n%s", playbook)
	}
	page, err := s.jobClient().GetJob(t.Context(), withToken(connect.NewRequest(&tsunev1.GetJobRequest{JobId: created.Id}), s.token))
	if err != nil {
		t.Fatal(err)
	}
	var total, implement int64
	runs := 0
	for _, run := range page.Msg.Runs {
		var measured int64
		for _, step := range run.Steps {
			measured += step.ContextTokens
			if step.Name == "implement" {
				implement = step.ContextTokens
			}
		}
		if measured > 0 {
			total += measured
			runs++
		}
	}
	if implement <= int64(len(router))/4 || runs != 2 {
		t.Fatalf("implement context tokens = %d with a %d byte router, runs that measured one = %d; want the implement run and its merge gate run", implement, len(router), runs)
	}

	client := tsunev1connect.NewInsightsServiceClient(http.DefaultClient, "http://"+s.address+"/api")
	stats, err := client.GetStats(t.Context(), withToken(connect.NewRequest(&tsunev1.GetStatsRequest{Days: 7}), s.token))
	if err != nil {
		t.Fatal(err)
	}
	if context := stats.Msg.GetContext(); context.GetTokens() != total || context.GetRuns() != int32(runs) {
		t.Fatalf("stats context = %v, want %d tokens over %d runs", context, total, runs)
	}
	today := stats.Msg.Daily[len(stats.Msg.Daily)-1]
	if today.GetContext().GetTokens() != total {
		t.Fatalf("today's context = %v, want %d tokens", today.GetContext(), total)
	}
}
