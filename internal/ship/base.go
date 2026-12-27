package ship

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/LeonBerner/tsune/internal/step/contract"
)

// FetchBase gets the commit that the base branch has on the forge now.
type FetchBase func(ctx context.Context) (string, error)

// forgeTimeout ends a question to the forge that has no answer. It leaves time for
// a base branch with much new work.
var forgeTimeout = 5 * time.Minute

// NoWorkError says that the branch has no commit beyond the base branch.
type NoWorkError struct{ Base string }

func (err *NoWorkError) Error() string {
	return "the branch has no work beyond " + contract.ShownRef(err.Base)
}

// currentBase gives the commit that a change starts from. Every command that compares
// with the base branch gets it here, because a step can move each ref of the workspace.
func currentBase(ctx context.Context, base string, fetch FetchBase, log io.Writer) (string, error) {
	base = cmp.Or(base, contract.DefaultBaseRef)
	if fetch == nil {
		return base, nil
	}
	shown := contract.ShownRef(base)
	fmt.Fprintf(log, "▸ Get %s from the forge\n", shown)
	ctx, cancel := context.WithTimeout(ctx, forgeTimeout)
	defer cancel()
	commit, err := fetch(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("the forge did not give the base branch %s in %s", shown, forgeTimeout)
	}
	if err != nil {
		return "", fmt.Errorf("the forge did not give the base branch %s: %s", shown, firstLine(err.Error(), err))
	}
	return commit, nil
}

// requireWork gives a NoWorkError that names the base as shown. An empty commit is work too.
func requireWork(ctx context.Context, git Git, base, head, shown string) error {
	count, err := gitOutput(ctx, git, "rev-list", "--count", base+".."+head)
	if err != nil {
		return fmt.Errorf("count the commits beyond %s: %w", contract.ShownRef(shown), err)
	}
	if count == "0" {
		return &NoWorkError{Base: shown}
	}
	return nil
}

type BaseOptions struct {
	Git Git
	// Base and FetchBase are as in PushOptions.
	Base      string
	FetchBase FetchBase
	Log       io.Writer
}

// FindBase gives the commit that the work of the branch starts from. Without work
// beyond it, it returns a NoWorkError.
func FindBase(ctx context.Context, options BaseOptions) (string, error) {
	base, err := FindTip(ctx, options)
	if err != nil {
		return "", err
	}
	return base, requireWork(ctx, options.Git, base, "HEAD", cmp.Or(options.Base, contract.DefaultBaseRef))
}

// FindTip gives the commit of the base, and does not look for work.
func FindTip(ctx context.Context, options BaseOptions) (string, error) {
	if options.Log == nil {
		options.Log = io.Discard
	}
	base, err := currentBase(ctx, options.Base, options.FetchBase, options.Log)
	if err != nil {
		return "", err
	}
	return commitOf(ctx, options.Git, base)
}
