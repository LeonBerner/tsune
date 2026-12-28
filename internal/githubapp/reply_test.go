package githubapp

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func changeTokenReply(t *testing.T, app *App, fake *fakeGitHub, change func(reply map[string]any)) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded := httptest.NewRecorder()
		fake.ServeHTTP(recorded, r)
		maps.Copy(w.Header(), recorded.Header())
		w.WriteHeader(recorded.Code)
		body := recorded.Body.Bytes()
		if recorded.Code == http.StatusCreated {
			var reply map[string]any
			if err := json.Unmarshal(body, &reply); err != nil {
				t.Error(err)
			}
			change(reply)
			body, _ = json.Marshal(reply)
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	app.WithBaseURL(server.URL, server.Client())
}

func withoutRepositories(reply map[string]any) { delete(reply, "repositories") }

func TestATokenWithoutItsRepositoriesNeedsANewLookOfTheOwner(t *testing.T) {
	remembering := func(t *testing.T, change func(map[string]any)) (*App, *fakeGitHub) {
		app, fake := newApp(t)
		changeTokenReply(t, app, fake, change)
		if token, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil || token != "ghs_scoped" {
			t.Fatalf("the first token = %q, err = %v", token, err)
		}
		return app, fake
	}
	for name, change := range map[string]func(map[string]any){
		"no list":       withoutRepositories,
		"an empty list": func(reply map[string]any) { reply["repositories"] = []any{} },
	} {
		t.Run("the same owner, "+name, func(t *testing.T) {
			app, fake := remembering(t, change)
			if token, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil || token != "ghs_scoped" {
				t.Fatalf("token = %q, err = %v", token, err)
			}
			if fake.lookups.Load() != 2 {
				t.Errorf("lookups = %d, want one for each token", fake.lookups.Load())
			}
		})
	}
	for name, apply := range ownerChanges {
		t.Run(name, func(t *testing.T) {
			app, fake := remembering(t, withoutRepositories)
			apply(fake)
			for range 2 {
				token, err := app.Token(t.Context(), "owner/repo", Permissions)
				if token != "" {
					t.Error("the caller got a token")
				}
				wantOtherOwner(t, err)
			}
		})
	}
	t.Run("the name belongs to another repository now", func(t *testing.T) {
		app, fake := remembering(t, withoutRepositories)
		fake.installed = map[string]int64{"elsewhere/repo": 42, "owner/repo": 43}
		fake.accounts[42] = "elsewhere"
		if _, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil {
			t.Fatal(err)
		}
		if last := fake.reached[len(fake.reached)-1]; last != "owner/repo" {
			t.Errorf("the caller got a token for %s", last)
		}
	})
}

func TestATokenForAnotherOwnerNeverReachesTheCaller(t *testing.T) {
	for name, each := range map[string]struct {
		owner   any
		refused bool
	}{
		"another owner": {map[string]string{"login": "elsewhere"}, true},
		"no owner":      {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			app, fake := newApp(t)
			changeTokenReply(t, app, fake, func(reply map[string]any) {
				repositories := reply["repositories"].([]any)
				repositories[len(repositories)-1].(map[string]any)["owner"] = each.owner
			})
			for range 2 {
				token, err := app.ReadToken(t.Context(), []string{"owner/repo", "owner/other"})
				if err == nil || token != "" {
					t.Fatalf("err = %v, want an error and no token", err)
				}
				if errors.Is(err, ErrRefused) != each.refused || !strings.Contains(err.Error(), "owner/other") || strings.Contains(err.Error(), "ghs_scoped") {
					t.Errorf("err = %v, want it to name owner/other and no token, and a refusal: %v", err, each.refused)
				}
			}
			if fake.lookups.Load() != 2 {
				t.Errorf("lookups = %d, want 2, because the App forgets that installation", fake.lookups.Load())
			}
		})
	}
}

func TestTheMessageAboutAnotherOwnerSaysWhatToDo(t *testing.T) {
	app, fake := newApp(t)
	fake.renameOwner(true)
	err := app.Installed(t.Context(), "owner/repo")
	if err == nil || !strings.Contains(err.Error(), "owner/repo now belongs to elsewhere and not to owner. Change the repository in the settings of Tsune to its new name") {
		t.Errorf("err = %v", err)
	}
}

type answers func(*http.Request) *http.Response

func (a answers) RoundTrip(request *http.Request) (*http.Response, error) { return a(request), nil }

func TestAnAppFollowsNoRedirectToAnotherAddressByDefault(t *testing.T) {
	app := New(1234, testKey(t))
	app.client.Transport = answers(func(request *http.Request) *http.Response {
		if request.URL.Host != "api.github.com" {
			t.Errorf("%s got a call", request.URL.Host)
		}
		return &http.Response{StatusCode: http.StatusMovedPermanently, Header: http.Header{"Location": {"https://github.example/installation?key=hidden"}}, Body: io.NopCloser(strings.NewReader("")), Request: request}
	})
	if err := app.Installed(t.Context(), "owner/repo"); err == nil || strings.Contains(err.Error(), "hidden") {
		t.Errorf("err = %v, want an error without the query of the redirect", err)
	}
}

func TestAnAppLeavesTheClientOfItsCallerAlone(t *testing.T) {
	client := &http.Client{}
	New(1234, testKey(t)).WithBaseURL("http://127.0.0.1", client)
	if client.CheckRedirect != nil {
		t.Error("the App changed the client of its caller")
	}
}
