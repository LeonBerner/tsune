package githubapp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

var tokenCalls = map[string]func(ctx context.Context, app *App) (string, error){
	"a token for a step": func(ctx context.Context, app *App) (string, error) {
		return app.Token(ctx, "owner/repo", Permissions)
	},
	"a token to read two repositories": func(ctx context.Context, app *App) (string, error) {
		return app.ReadToken(ctx, []string{"owner/repo", "owner/other"})
	},
	"a token that is kept": func(ctx context.Context, app *App) (string, error) {
		return app.CachedToken(ctx, "owner/repo")
	},
	"a token to run checks again": func(ctx context.Context, app *App) (string, error) {
		return app.RerunToken(ctx, "owner/repo")
	},
}

func (f *fakeGitHub) moveRepository(redirects bool) {
	f.installed = map[string]int64{"owner/other": 42, "elsewhere/repo": 77, "elsewhere/other": 77}
	f.accounts[77] = "elsewhere"
	f.moved = move{from: "owner/repo", to: "elsewhere/repo", redirects: redirects}
}

func (f *fakeGitHub) renameOwner(redirects bool) {
	f.installed = map[string]int64{"elsewhere/repo": 42, "elsewhere/other": 42}
	f.accounts[42] = "elsewhere"
	f.moved = move{from: "owner/repo", to: "elsewhere/repo", redirects: redirects}
}

var ownerChanges = map[string]func(*fakeGitHub){
	"the repository moved, and GitHub redirects":     func(f *fakeGitHub) { f.moveRepository(true) },
	"the repository moved, and GitHub answers":       func(f *fakeGitHub) { f.moveRepository(false) },
	"the owner has a new name, and GitHub redirects": func(f *fakeGitHub) { f.renameOwner(true) },
	"the owner has a new name, and GitHub answers":   func(f *fakeGitHub) { f.renameOwner(false) },
}

func wantOtherOwner(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrRefused) {
		t.Errorf("err = %v, want a refusal", err)
	}
	if err == nil || !strings.Contains(err.Error(), "owner/repo") || !strings.Contains(err.Error(), "elsewhere") {
		t.Errorf("err = %v, want it to name owner/repo and its owner now, elsewhere", err)
	}
}

func TestATokenIsForTheOwnerThatTheCallerNamed(t *testing.T) {
	for change, apply := range ownerChanges {
		for what, call := range tokenCalls {
			t.Run(change+", "+what, func(t *testing.T) {
				app, fake := newApp(t)
				apply(fake)
				for range 2 {
					token, err := call(t.Context(), app)
					if token != "" {
						t.Errorf("the caller got a token for %q", fake.reached)
					}
					wantOtherOwner(t, err)
				}
				if len(fake.reached) != 0 {
					t.Errorf("GitHub made a token for %q", fake.reached)
				}
			})
		}
	}
}

func TestARememberedInstallationIsForTheOwnerThatTheCallerNamed(t *testing.T) {
	for change, apply := range ownerChanges {
		t.Run(change, func(t *testing.T) {
			app, fake := newApp(t)
			if _, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil {
				t.Fatal(err)
			}
			apply(fake)
			for range 2 {
				token, err := app.ReadToken(t.Context(), []string{"owner/repo", "owner/other"})
				if token != "" {
					t.Errorf("the caller got a token for %q", fake.reached)
				}
				wantOtherOwner(t, err)
			}
		})
	}
}

func TestATokenIsNotForThePreviousOwnerOfAName(t *testing.T) {
	app, fake := newApp(t)
	if _, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil {
		t.Fatal(err)
	}
	fake.installed = map[string]int64{"elsewhere/repo": 42, "owner/repo": 43}
	fake.accounts[42] = "elsewhere"
	fake.reached = nil
	if token, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil && token != "" || err == nil && fake.reached[len(fake.reached)-1] != "owner/repo" {
		t.Errorf("the caller got a token for %q, err = %v; want one for owner/repo, or an error", fake.reached, err)
	}
	if _, err := app.Token(t.Context(), "owner/repo", Permissions); err != nil || fake.reached[len(fake.reached)-1] != "owner/repo" {
		t.Errorf("the next call got a token for %q, err = %v; want one for owner/repo", fake.reached, err)
	}
}

func TestAnOwnerIsTheSameInEachCaseOfItsLetters(t *testing.T) {
	app, fake := newApp(t)
	fake.accounts[42] = "OWNER"
	for _, repository := range []string{"owner/repo", "Owner/Repo"} {
		for range 2 {
			if token, err := app.Token(t.Context(), repository, Permissions); err != nil || token != "ghs_scoped" {
				t.Errorf("%s: token = %q, err = %v", repository, token, err)
			}
		}
		if err := app.Installed(t.Context(), repository); err != nil {
			t.Errorf("%s: %v", repository, err)
		}
	}
}

func TestAnInstallationWithNoOwnerGivesNoToken(t *testing.T) {
	app, fake := newApp(t)
	delete(fake.accounts, 42)
	fake.installed["/repo"] = 42
	token, err := app.Token(t.Context(), "owner/repo", Permissions)
	if err == nil || token != "" || len(fake.reached) != 0 {
		t.Fatalf("GitHub made a token for %q, err = %v; want an error and no token", fake.reached, err)
	}
	if errors.Is(err, ErrRefused) {
		t.Errorf("err = %v, want no refusal, because GitHub did not say no", err)
	}
}

func TestInstalledSaysThatARepositoryHasAnotherOwner(t *testing.T) {
	for change, apply := range ownerChanges {
		t.Run(change, func(t *testing.T) {
			app, fake := newApp(t)
			if err := app.Installed(t.Context(), "owner/repo"); err != nil {
				t.Fatal(err)
			}
			apply(fake)
			wantOtherOwner(t, app.Installed(t.Context(), "owner/repo"))
		})
	}
}
