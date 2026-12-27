package ship

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTheTipIsACommitAlsoWhenTheBaseIsAName(t *testing.T) {
	git := repoGit(checksRepo(t, ""))
	want, err := gitOutput(t.Context(), git, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if tip, err := FindTip(t.Context(), BaseOptions{Git: git, Base: "HEAD"}); err != nil || tip != want {
		t.Errorf("tip = %q, err = %v, want %s", tip, err, want)
	}
}

func TestEachQuestionForTheBaseHasTheSameLimit(t *testing.T) {
	limit := forgeTimeout
	forgeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { forgeTimeout = limit })
	const base, want = "refs/remotes/origin/main", "the forge did not give the base branch origin/main in 50ms"
	for name, test := range map[string]struct {
		ask  func(ctx context.Context, git Git, fetch FetchBase, control string) error
		want string
	}{
		"push": {func(ctx context.Context, git Git, fetch FetchBase, _ string) error {
			return Push(ctx, PushOptions{Branch: jobBranch, Git: git, Base: base, FetchBase: fetch})
		}, "pushed nothing, because " + want},
		"check": {func(ctx context.Context, git Git, fetch FetchBase, control string) error {
			_, err := RunChecks(ctx, ChecksOptions{Git: git, Base: base, FetchBase: fetch, Control: control})
			return err
		}, "checked nothing, because " + want},
		"verify": {func(ctx context.Context, git Git, fetch FetchBase, control string) error {
			_, err := Verify(ctx, VerifyOptions{Git: git, Base: base, FetchBase: fetch, Control: control})
			return err
		}, "checked nothing, because " + want},
		"tripwire": {func(ctx context.Context, git Git, fetch FetchBase, _ string) error {
			_, err := RunTripwire(ctx, TripwireOptions{Git: git, Base: base, FetchBase: fetch})
			return err
		}, "the tripwire looked at nothing, because " + want},
		"base": {func(ctx context.Context, git Git, fetch FetchBase, _ string) error {
			_, err := FindBase(ctx, BaseOptions{Git: git, Base: base, FetchBase: fetch})
			return err
		}, want},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			fetch := func(ctx context.Context) (string, error) {
				asked++
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Second):
				}
				return "", errors.New("signal: killed")
			}
			if err := test.ask(t.Context(), repoGit(checksRepo(t, "")), fetch, t.TempDir()); err == nil || err.Error() != test.want || asked != 1 {
				t.Errorf("err = %v after %d questions, want %q after one", err, asked, test.want)
			}
		})
	}
}
