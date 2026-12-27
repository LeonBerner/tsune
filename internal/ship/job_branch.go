package ship

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const branchRefs = "refs/heads/"

type otherBranchError struct{ now, job string }

func (err *otherBranchError) Error() string {
	place := "is on no branch"
	if err.now != "" {
		place = "is on the branch " + err.now
	}
	return fmt.Sprintf("the workspace %s and not on %s, the branch of the job", place, err.job)
}

// jobHead gives the commit of the job's branch, which must be checked out. Everything after it uses this
// commit, because a process that a step left can move the branch. Without a branch it gives HEAD.
func jobHead(ctx context.Context, git Git, branch string) (string, error) {
	if branch == "" {
		return "HEAD", nil
	}
	now, err := gitOutput(ctx, git, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		now = ""
	}
	if now != branchRefs+branch {
		return "", &otherBranchError{now: strings.TrimPrefix(now, branchRefs), job: branch}
	}
	return gitOutput(ctx, git, "rev-parse", "--verify", branchRefs+branch+"^{commit}")
}

// refuse ends a push that nobody can allow. It says where the work is and what to do next.
func refuse(ctx context.Context, options PushOptions, base, head, next string, cause error, log io.Writer) error {
	place := "The work could not be saved as a patch, so it is only in the workspace"
	if keepPatch(ctx, options, base, head, log) {
		place = "The work is in " + filepath.Base(options.Patch)
	}
	return fmt.Errorf("pushed nothing, because %s. %s. %s", firstLine(cause.Error(), cause), place, next)
}

// refuseBranch saves the work of the branch that is checked out, or that of the job's branch when the other
// one has none.
func refuseBranch(ctx context.Context, options PushOptions, base string, cause error, log io.Writer) error {
	other, wrong := errors.AsType[*otherBranchError](cause)
	if !wrong {
		return refuse(ctx, options, base, "HEAD", "Repair the branch, and run the job again from this step", cause, log)
	}
	head := "HEAD"
	if requireWork(ctx, options.Git, base, head, options.Base) != nil {
		head = branchRefs + other.job
	}
	return refuse(ctx, options, base, head, "Put the work on "+other.job+" and switch to it, then run the job again from this step", cause, log)
}

// follow makes the job's branch follow the one on the forge, as git push -u does. Git does not do it for a
// push that names a commit.
func follow(ctx context.Context, git Git, branch string) error {
	for _, setting := range [][2]string{{"remote", "origin"}, {"merge", branchRefs + branch}} {
		if _, err := gitOutput(ctx, git, "config", "branch."+branch+"."+setting[0], setting[1]); err != nil {
			return err
		}
	}
	return nil
}
