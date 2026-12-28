package controlplane_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/identity"
	"github.com/LeonBerner/tsune/internal/runs"
)

const (
	builtInName  = "built/in"
	builtInToken = identity.TokenPrefix + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func startWithBuiltIn(t *testing.T) (p, atItsAddress *planetest.Plane) {
	t.Helper()
	p = planetest.Start(t, planetest.Options{BuiltIn: planetest.BuiltIn{Name: builtInName, Token: builtInToken}})
	own := *p
	own.URL = p.RunnerURL
	return p, &own
}

func TestTheTokenOfTheBuiltInRunnerWorksOnlyForTheRunnerProtocol(t *testing.T) {
	p, own := startWithBuiltIn(t)
	runner := own.RunnerWith(builtInName, builtInToken)
	if _, err := runner.Exchange(t); err != nil {
		t.Fatalf("the built-in runner cannot connect: %v", err)
	}
	job := p.StartJob(t, planetest.NewJob("k"))
	run := runner.Next(t)
	runner.Complete(t, run.RunID, runnerv1.Completion{State: string(runs.Succeeded), Report: &runnerv1.Report{Outcome: "no_change", Summary: "Done"}})
	p.WaitForState(t, job.Id, tsunev1.JobState_JOB_STATE_DONE)
	if listed := p.Job(t, job.Id).Runs; len(listed) != 1 || listed[0].Runner != builtInName {
		t.Errorf("runs = %v, want the one of the built-in runner", listed)
	}

	caller := p.WithToken(builtInToken)
	for _, method := range planetest.Methods() {
		if _, public := publicAnswers[string(method.FullName())]; public {
			continue
		}
		if answer := caller.Post(t, planetest.PathOf(method), map[string]any{}); answer.Status != http.StatusForbidden && answer.Status != http.StatusUnauthorized {
			t.Errorf("%s = %d for the token of the runner, want it refused", method.FullName(), answer.Status)
		}
	}
	for _, token := range planetest.Must(t, p.Operator.Tokens.ListTokens, &tsunev1.ListTokensRequest{}).Tokens {
		if token.Name == builtInName {
			t.Errorf("the database holds the token %v", token)
		}
	}
	for _, wrong := range []string{"", identity.TokenPrefix, builtInToken[:len(builtInToken)-1], builtInToken + "0"} {
		if _, err := own.RunnerWith(builtInName, wrong).Exchange(t); connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("the token %q got %v, want it refused", wrong, err)
		}
	}
}

func TestTheTokenOfTheBuiltInRunnerCountsOnlyAtItsOwnAddress(t *testing.T) {
	p, _ := startWithBuiltIn(t)
	if _, err := p.RunnerWith(builtInName, builtInToken).Exchange(t); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("err = %v, want it refused at the address for people", err)
	}
}

func TestAServerWithNoBuiltInRunnerRefusesTheEmptyToken(t *testing.T) {
	p := planetest.Start(t, planetest.Options{})
	if _, err := p.RunnerWith("", "").Exchange(t); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("err = %v, want it refused", err)
	}
}

func TestTheAddressOfTheBuiltInRunnerServesOnlyItsProtocol(t *testing.T) {
	p, own := startWithBuiltIn(t)
	send := func(method, path, token string, change func(*http.Request)) int {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, own.URL+path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		change(request)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("the address of the built-in runner does not answer: %v", err)
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}
	unchanged := func(*http.Request) {}

	for _, method := range planetest.Methods() {
		if status := send(http.MethodPost, planetest.PathOf(method), p.Operator.Token, unchanged); status != http.StatusNotFound {
			t.Errorf("%s = %d for an operator, want no such page", method.FullName(), status)
		}
	}
	for _, path := range []string{"/", "/healthz", "/metrics", "/auth/github/login"} {
		if status := send(http.MethodGet, path, p.Operator.Token, unchanged); status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want no such page", path, status)
		}
	}
	for name, test := range map[string]struct {
		token  string
		change func(*http.Request)
		want   int
	}{
		"an operator":                {p.Operator.Token, unchanged, http.StatusForbidden},
		"a name that points here":    {builtInToken, func(r *http.Request) { r.Host = "evil.example" }, http.StatusMisdirectedRequest},
		"a page of another web site": {builtInToken, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, http.StatusForbidden},
	} {
		if status := send(http.MethodPost, planetest.ExchangePath, test.token, test.change); status != test.want {
			t.Errorf("%s = %d, want %d", name, status, test.want)
		}
	}
}
