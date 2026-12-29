package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
)

const filledPipeline = `description: Build and publish.
timeout: 5m
work: [implement]
steps:
  - {name: checkout, run: checkout.sh}
  - {name: implement, agent: implement}
  - {name: look, gate: {message: "Go on?", send_back_to: implement}}
  - name: publish
    run: |
      echo Work > "$TSUNE_DIR/pr-body.md"
      tsune push
      tsune pr open --title Work --body-file "$TSUNE_DIR/pr-body.md"
`

func repositoryFilesOf(owner string) map[string]string {
	return map[string]string{
		"pipelines/default.yaml": "steps:\n  - {name: build, agent: builder, skills: [house]}\n",
		"agents/builder.md":      "---\nharness: claude\n---\nTHE AGENT OF " + owner + "\n",
		"skills/house/SKILL.md":  "---\nname: house\ndescription: The rules of the house.\n---\nTHE SKILL OF " + owner + "\n",
	}
}

func TestAJobTakesItsAgentAndSkillFromTheDefaultBranchAndNeverFromItsOwn(t *testing.T) {
	s := startWith(t, options{
		projects: "projects: {}\n",
		factory: func(t *testing.T, directory string) {
			writeFile(t, filepath.Join(directory, "pipelines", "default.yaml"), filledPipeline, 0o600)
			writeFile(t, filepath.Join(directory, "pipelines", "plain.yaml"), "description: No work part.\nsteps:\n  - {name: go, run: exit 1}\n", 0o600)
		},
		claude: func(output string) string {
			return `#!/bin/sh
cat > /dev/null
{ echo "agent: $*" | grep -o 'THE AGENT OF [A-Z]*'; grep -h 'THE SKILL OF' "$TSUNE_DIR"/repository/skills/house/SKILL.md; } >> ` + output + `/work
if [ -d ` + output + `/own ]; then cp -R ` + output + `/own/. .tsune/; fi
echo work >> work.txt
git add .
git commit --quiet -m Work
echo '{"type":"result","subtype":"success","num_turns":1}'
`
		},
	})
	seed := t.TempDir()
	git(t, seed, "clone", "--quiet", s.remote, ".")
	files := repositoryFilesOf("MAIN")
	files["pipelines/ghost.yaml"], files["pipelines/plain.yaml"] = files["pipelines/default.yaml"], files["pipelines/default.yaml"]
	for name, body := range files {
		writeFile(t, filepath.Join(seed, ".tsune", name), body, 0o600)
	}
	git(t, seed, "add", ".")
	git(t, seed, "commit", "--quiet", "-m", "Add an agent, a skill and pipelines")
	git(t, seed, "push", "--quiet", "origin", "main")

	const once = "THE AGENT OF MAIN\nTHE SKILL OF MAIN\n"
	first := s.createPromptJob(t, "api:first", "", "Add a thing").Id
	s.waitForState(t, first, jobs.Waiting)
	if got := s.read(t, "work"); got != once {
		t.Fatalf("the agent worked with %q, want %q", got, once)
	}
	log := s.logOfItsOnlyRun(t, first)
	for _, want := range []string{"pipelines/ghost.yaml", "pipelines/plain.yaml"} {
		if strings.Count(log, want) != 1 {
			t.Errorf("the output of the run does not name %s once:\n%s", want, log)
		}
	}

	for name, body := range repositoryFilesOf("BRANCH") {
		writeFile(t, filepath.Join(s.output, "own", name), body, 0o600)
	}
	if err := os.Remove(filepath.Join(s.output, "work")); err != nil {
		t.Fatal(err)
	}
	second := s.createPromptJob(t, "api:second", "", "Change the agent").Id
	s.commitsAtGate(t, second, 1)
	if _, err := s.jobClient().SendBackGate(t.Context(), withToken(connect.NewRequest(&tsunev1.SendBackGateRequest{JobId: second, Message: "Again."}), s.token)); err != nil {
		t.Fatal(err)
	}
	s.commitsAtGate(t, second, 2)
	if got := s.read(t, "work"); got != once+once {
		t.Errorf("the agent worked with %q, want the files of the default branch in both runs", got)
	}
	if _, err := s.jobClient().ApproveGate(t.Context(), withToken(connect.NewRequest(&tsunev1.ApproveGateRequest{JobId: second}), s.token)); err != nil {
		t.Fatal(err)
	}
	s.waitForState(t, second, jobs.Failed)
	held := s.job(t, second).HeldPush
	if findings := strings.Join(held.GetFindings(), "\n"); !strings.Contains(findings, ".tsune/agents/builder.md") {
		t.Fatalf("the push is held for %q, want the agent that the job changed", findings)
	}
	if _, err := s.jobClient().RerunJob(t.Context(), withToken(connect.NewRequest(&tsunev1.RerunJobRequest{JobId: second, FromStep: "publish", AllowHeldPush: true, RunId: held.GetRunId()}), s.token)); err != nil {
		t.Fatal(err)
	}
	branch := s.waitForState(t, second, jobs.PRReady).Branch()
	if got := git(t, s.remote, "show", branch+":.tsune/agents/builder.md"); !strings.Contains(got, "THE AGENT OF BRANCH") {
		t.Errorf("the branch has the agent %q, want the change of the job on it", got)
	}
	history, err := s.store.RunsOf(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	for _, run := range history {
		ran = append(ran, stepStates(run))
	}
	if want := []string{
		"checkout=succeeded build=succeeded look=waiting publish=skipped",
		"checkout=succeeded build=succeeded look=waiting publish=skipped",
		"checkout=succeeded build=skipped look=skipped publish=failed",
		"checkout=succeeded build=skipped look=skipped publish=succeeded",
	}; !slices.Equal(ran, want) {
		t.Errorf("the runs were %q, want %q", ran, want)
	}
}
