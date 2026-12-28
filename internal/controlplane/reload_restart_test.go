package controlplane_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/runs"
)

func (r *reloadable) needsARestart(t *testing.T, settings ...string) {
	t.Helper()
	for _, reload := range []string{"the first", "a second"} {
		if needed := r.reload(t).RestartNeeded; !slices.Equal(needed, settings) {
			t.Fatalf("%s reload says restart_needed = %v, want %v", reload, needed, settings)
		}
	}
}

func TestReloadTreatsPublicURLTrustedProxiesAndAuthAsRestartOnly(t *testing.T) {
	const server = "server:\n  listen: 127.0.0.1:0\n  factory: factory\n  default_pipeline: default\n"
	r := startReloadable(t, planetest.Options{}, server+"  public_url: http://127.0.0.1:7331\n")
	r.configure(t, server+"  public_url: https://tsune.example.com\n  trusted_proxies: [127.0.0.1]\n", "auth:\n  disable_token_signin: true\n  github:\n    enabled: true\n")
	r.needsARestart(t, "server.public_url", "server.trusted_proxies", "auth")

	if status := planetest.Must(t, r.Anyone().Identity.GetAuthStatus, &tsunev1.GetAuthStatusRequest{}); !slices.Equal(status.Methods, []tsunev1.AuthMethod{tsunev1.AuthMethod_AUTH_METHOD_TOKEN}) {
		t.Fatalf("sign-in after the reload = %v, want tokens and no GitHub", status)
	}
	r.SignIn(t, r.Operator.Token)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, r.URL+"/api/tsune.v1.IdentityService/SignIn", strings.NewReader(`{"token":"wrong"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Forwarded-For", "203.0.113.9")
	r.Log.Forget()
	if answer := r.Anyone().Do(t, request); answer.Status != http.StatusUnauthorized {
		t.Fatalf("a wrong token answered %d", answer.Status)
	}
	if strings.Contains(r.Log.String(), `"ip":"203.0.113.9"`) || !strings.Contains(r.Log.String(), `"ip":"127.0.0.1"`) {
		t.Fatalf("log = %s, want the address of the sender and not the one it forwards", r.Log)
	}
	job := r.start(t, "job", "default")
	if run := r.NewRunner(t, "runner-1").Next(t); run.JobURL != "http://127.0.0.1:7331/#/jobs/"+job.Id {
		t.Fatalf("the job's URL = %q, want the old public URL", run.JobURL)
	}
}

func TestReloadTreatsNotifyWebhookAndTheOTLPEndpointAsRestartOnly(t *testing.T) {
	received := make(chan string, 4)
	hook := func(name string) string {
		web := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
			_, _ = io.Copy(io.Discard, request.Body)
			received <- name
		}))
		t.Cleanup(web.Close)
		return "notify:\n  webhook: " + web.URL + "/" + name + "-secret\n"
	}
	r := startReloadable(t, planetest.Options{}, hook("old"))
	r.configure(t, hook("new"), "telemetry:\n  otlp_endpoint: http://127.0.0.1:4318\n")
	r.needsARestart(t, "notify.webhook", "telemetry.otlp_endpoint")

	job := r.start(t, "fails", "default")
	if stored, err := r.Stores.Jobs.Job(t.Context(), job.Id); err != nil || stored.TraceID != "" {
		t.Fatalf("a reload turned traces on: trace ID %q, err = %v", stored.TraceID, err)
	}
	runner := r.NewRunner(t, "runner-1")
	runner.Complete(t, runner.Next(t).RunID, runnerv1.Completion{State: string(runs.Failed), Error: "exit 1"})
	select {
	case name := <-received:
		if name != "old" {
			t.Fatalf("the %s webhook was called, want the old one", name)
		}
	case <-time.After(soon):
		t.Fatal("no webhook was called")
	}
}

func TestAReloadAddsNoPathThatTheBuiltInRunnerDidNotCloseAtItsStart(t *testing.T) {
	github := planetest.NewGitHubAPI(t)
	github.App(t, "owner/alpha")
	r := startReloadable(t, planetest.Options{GitHubAPI: github, BuiltIn: planetest.BuiltIn{Name: builtInName, Token: builtInToken}})
	made, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(string(r.files), "app.pem"), string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(made)})))
	put(t, filepath.Join(string(r.files), "other", "pipelines", "elsewhere.yaml"), "description: Elsewhere.\nsteps:\n  - name: work\n    run: echo elsewhere\n")
	withApp := func(handle, key string) string {
		return "github:\n  handle: " + handle + "\n  repositories: [owner/alpha]\n  app:\n    id: 7\n    " + key + "\n"
	}
	const server = "server:\n  listen: 127.0.0.1:0\n  run_timeout: 30m\n"

	r.configure(t, server+"  factory: other\n", withApp("app[bot]", "private_key_file: app.pem"))
	r.needsARestart(t, "github.app", "server.factory", "github.handle")
	if github := githubSettings(t, r.Plane, true); github.App != nil || github.Handle != "tsune-bot" {
		t.Errorf("github = %v, want the old account before a restart", github)
	}
	r.configure(t, withApp("tsune-bot", "private_key_command: [sh, "+filepath.Join(string(r.files), "key.sh")+"]"))
	r.needsARestart(t, "github.app")
	r.configure(t, withApp("app[bot]", "private_key_file: app.pem\n  review_bots: [tsune-bot]"))
	r.refuses(t, "Tsune's own account")
	r.start(t, "job", "legacy")

	r.configure(t, server+"  factory: other\n  default_pipeline: elsewhere\n")
	r.refuses(t, "only a restart changes server.factory")

	r.configure(t, withApp("tsune-bot", "private_key_command: [cat, app.pem]"))
	if reloaded := r.changes(t, "github.app: enabled"); len(reloaded.RestartNeeded) != 0 {
		t.Errorf("restart_needed = %v, want none for a key that no file of the settings holds", reloaded.RestartNeeded)
	}

	folder := filepath.Join(string(r.files), "factory")
	if err := errors.Join(os.Rename(folder, folder+"-1"), os.Symlink("other", folder)); err != nil {
		t.Fatal(err)
	}
	r.configure(t, server+"  factory: factory\n  default_pipeline: elsewhere\n")
	r.refuses(t, "server.factory: "+folder+" now leads to ")
}
