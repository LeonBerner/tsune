package e2e

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/database"
	"github.com/LeonBerner/tsune/internal/jobs"
	jobstore "github.com/LeonBerner/tsune/internal/jobs/store"
	"github.com/LeonBerner/tsune/internal/sandboxtest"
)

func TestOnANewMachineOneCommandTakesAJobToItsPullRequest(t *testing.T) {
	for name, flags := range map[string][]string{"with GH_TOKEN": nil, "with the login of the GitHub CLI": {"--gh-login=yes"}} {
		t.Run(name, func(t *testing.T) { runOnANewMachine(t, flags...) })
	}
}

func runOnANewMachine(t *testing.T, flags ...string) {
	const ofThePerson, ofTheServer = "must-not-leak-login", "must-not-leak-metrics"
	sandboxtest.Need(t)
	found := prepare(t, options{claude: claudeScript, noFactory: true})
	if len(flags) > 0 {
		t.Setenv("GH_TOKEN", "")
		t.Setenv("TSUNE_READ_TOKEN", "")
		found.github.SetStoredLogin(ofThePerson)
	} else {
		t.Setenv("GH_TOKEN", ofThePerson)
	}
	home := t.TempDir()
	folder := filepath.Join(home, ".tsune")
	opensTheFakes := filepath.Join(folder, "runner.yaml")
	writeFile(t, opensTheFakes, fmt.Sprintf("sandbox:\n  write: [%q, %q, %q]\n", found.output, found.github.Folder(), found.remote), 0o600)
	tsune := func(args ...string) *exec.Cmd {
		command := exec.Command(filepath.Join(tsuneBin, "tsune"), args...)
		command.Dir = t.TempDir()
		command.Env = append(os.Environ(), "HOME="+home, "TSUNE_LISTEN=127.0.0.1:0", "TSUNE_URL=", "TSUNE_TOKEN=", "DATABASE_URL=", config.MetricsTokenEnv+"="+ofTheServer)
		return command
	}
	server, log := tsune(append([]string{"start"}, flags...)...), &lockedBuffer{}
	server.Stdout, server.Stderr = log, log
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = server.Wait(); close(exited) }()
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		<-exited
		if t.Failed() {
			t.Logf("log of the server:\n%s", log)
		}
	})
	var address string
	eventually(t, "the server to listen", func() bool {
		select {
		case <-exited:
			t.Fatalf("the server ended:\n%s", log)
		default:
		}
		if match := regexp.MustCompile(`listening on http://(\S+)`).FindStringSubmatch(log.String()); match != nil {
			address = match[1]
		}
		return address != ""
	})
	if err := os.Remove(opensTheFakes); err != nil {
		t.Fatal(err)
	}
	token, err := os.ReadFile(filepath.Join(folder, "state", "commands.token"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(folder, "state", "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &system{db: db, store: jobstore.New(db), remote: found.remote, output: found.output, github: found.github, address: address, token: strings.TrimSpace(string(token))}

	request := &tsunev1.CreateJobRequest{Key: "first", Repository: "owner/repo", Work: &tsunev1.CreateJobRequest_Prompt{Prompt: "Add a thing"}}
	if _, err := s.jobClient().CreateJob(t.Context(), withToken(connect.NewRequest(request), s.token)); connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("err = %v, want no job on a repository that nobody named", err)
	}
	setup := tsunev1connect.NewSetupServiceClient(http.DefaultClient, "http://"+address+"/api")
	if _, err := setup.AddProject(t.Context(), withToken(connect.NewRequest(&tsunev1.AddProjectRequest{Repository: "owner/repo"}), s.token)); err != nil {
		t.Fatal(err)
	}

	s.wantRunnerOfStart(t)
	job := s.waitForState(t, s.createJob(t, request).Id, jobs.PRReady)
	if job.PRNumber != 7 || len(s.github.Merged()) != 0 {
		t.Errorf("pull request %d, merged %v; want an open pull request that waits for the person", job.PRNumber, s.github.Merged())
	}
	environment := s.read(t, "env")
	for _, secret := range []string{ofThePerson, ofTheServer, "fixture-anthropic", s.token} {
		if strings.Contains(environment, secret) {
			t.Errorf("a step gets the secret %q:\n%s", secret, environment)
		}
	}
	if !strings.Contains(environment, "ANTHROPIC_API_KEY=tsune-placeholder-") {
		t.Errorf("the agent cannot use the exported key:\n%s", environment)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 1 {
		t.Errorf("the folder holds %v, err = %v; want only state", entries, err)
	}
}
