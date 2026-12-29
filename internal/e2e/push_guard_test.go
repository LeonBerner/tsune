package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobs"
)

func TestAWorkflowChangeIsHeldUntilAPersonAllowsThePush(t *testing.T) {
	s := startWith(t, options{claude: func(output string) string {
		return "#!/bin/sh\n" + fakeLaterSteps(output) + `cat > /dev/null
echo '- None.' > "$TSUNE_DIR/assumptions.md"
mkdir -p .github/workflows
echo 'on: push' > .github/workflows/ci.yml
git add --all
git commit --quiet -m 'change the workflow'
`
	}})
	branches := func() string { return git(t, s.remote, "for-each-ref", "--format=%(refname:short)", "refs/heads") }

	created := s.createPromptJob(t, "held-push", "default", "Change the workflow")
	s.waitForState(t, created.Id, jobs.Failed)
	held := s.jobDetail(t, created.Id)
	push := held.Job.HeldPush
	if push.GetStep() != "publish" || !slices.Equal(push.GetFindings(), []string{"changes protected path .github/workflows/ci.yml"}) {
		t.Fatalf("held push = %v", push)
	}
	if run := held.Runs[len(held.Runs)-1]; !run.HasCheckpoint || !run.HasPatch {
		t.Fatalf("run = %v, want its change saved as a patch and a checkpoint", run)
	}
	if got := branches(); got != "main" {
		t.Fatalf("the remote has branches %q, want only main", got)
	}

	if _, err := s.jobClient().RerunJob(t.Context(), withToken(connect.NewRequest(&tsunev1.RerunJobRequest{JobId: created.Id, FromStep: "publish", AllowHeldPush: true, RunId: push.GetRunId()}), s.token)); err != nil {
		t.Fatal(err)
	}
	s.waitForState(t, created.Id, jobs.PRReady)
	if got := branches(); !strings.Contains(got, "tsune/"+created.Id) {
		t.Fatalf("the remote has branches %q, want the job's", got)
	}
	if merged := s.github.Merged(); len(merged) != 0 {
		t.Fatalf("merged = %v, want the tripwire to leave the pull request to a person", merged)
	}
}

func TestAPipelinesScannerHoldsAPush(t *testing.T) {
	saw := filepath.Join(t.TempDir(), "saw")
	s := startWith(t, options{claude: claudeScript, factory: func(t *testing.T, directory string) {
		writeFile(t, filepath.Join(directory, "pipelines", "scanned.yaml"), "extends: default\ndescription: Scanned.\npush_guard:\n  scanner: '{ env; cat; } > "+saw+"; echo leaked; exit 1'\n", 0o600)
	}})
	created := s.createPromptJob(t, "scanned", "scanned", "Add a thing")
	s.waitForState(t, created.Id, jobs.Failed)
	if findings := strings.Join(s.job(t, created.Id).HeldPush.GetFindings(), ";"); !strings.Contains(findings, "does not pass the scanner (exit status 1)") {
		t.Fatalf("findings = %q", findings)
	}
	body, err := os.ReadFile(saw)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(body); strings.Contains(text, "GH_TOKEN=") || strings.Contains(text, "GITHUB_TOKEN=") || strings.Contains(text, "TSUNE_BASE_REF=") || strings.Contains(text, "TSUNE_JOB_ID=") || !strings.Contains(text, "XDG_CONFIG_HOME=") {
		t.Fatalf("the scanner's environment:\n%s", text)
	}
}

func TestAHeldPushNamesAFileOnlyAsCodeInItsComment(t *testing.T) {
	const effect = "@octocat ![x](evil.example)"
	s := startWith(t, options{claude: func(output string) string {
		return "#!/bin/sh\n" + fakeLaterSteps(output) + `cat > /dev/null
echo '- None.' > "$TSUNE_DIR/assumptions.md"
mkdir -p .github
cp -R ` + output + `/workflows .github/workflows
git add --all
git commit --quiet -m 'change the workflows'
`
	}})
	for _, name := range []string{effect, "` " + effect, "a\n\n" + effect, strings.Repeat(effect+" ", 8)} {
		writeFile(t, filepath.Join(s.output, "workflows", name+".yml"), "on: push\n", 0o600)
	}
	s.github.SetIssue(5, "Change the workflows", "Change them.")
	created := s.createJob(t, &tsunev1.CreateJobRequest{
		Key: "hostile-names", Repository: "owner/repo", Pipeline: "default", Work: &tsunev1.CreateJobRequest_IssueNumber{IssueNumber: 5},
	})
	s.waitForState(t, created.Id, jobs.Failed)
	if findings := s.job(t, created.Id).HeldPush.GetFindings(); len(findings) != 4 {
		t.Fatalf("findings = %q, want one for each file", findings)
	}

	comment := ""
	eventually(t, "the comment on the issue", func() bool {
		for _, post := range s.github.Posted() {
			if post.Number == 5 && strings.Contains(post.Body, "Push held") {
				comment = post.Body
			}
		}
		return comment != ""
	})
	code := regexp.MustCompile("`[^`\r\n]+`")
	named := 0
	for _, each := range code.FindAllString(comment, -1) {
		if strings.Contains(each, "octocat") {
			named++
		}
		if utf8.RuneCountInString(each) > 100 {
			t.Errorf("the comment has a name of %d characters", utf8.RuneCountInString(each))
		}
	}
	if named != 4 {
		t.Errorf("the comment shows %d of 4 names as code:\n%s", named, comment)
	}
	outside := code.ReplaceAllString(comment, "")
	for _, live := range []string{"octocat", "![", "evil", "`"} {
		if strings.Contains(outside, live) {
			t.Errorf("outside of code, the comment has %q:\n%s", live, comment)
		}
	}
}
