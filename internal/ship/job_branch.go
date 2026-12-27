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
	return fmt.Sprintf("HEAD %s and not on %s, the branch of the job", place, err.job)
}

// jobHead gives the commit of the job's branch, which must be checked out. Everything after it uses this
// commit, because a process that a step left can move the branch.
func jobHead(ctx context.Context, git Git, branch string) (string, error) {
	now, err := gitOutput(ctx, git, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		now = ""
	}
	if now != branchRefs+branch {
		return "", &otherBranchError{now: strings.TrimPrefix(now, branchRefs), job: branch}
	}
	return gitOutput(ctx, git, "rev-parse", "--verify", branchRefs+branch+"^{commit}")
}

// refuse ends a push that nobody can allow. The workspace goes away with the run, so a person has only the
// patch, if there is one.
func refuse(ctx context.Context, options PushOptions, base, head string, cause error, log io.Writer) error {
	next := "Run the job again from the start"
	if other, wrong := errors.AsType[*otherBranchError](cause); wrong {
		next = "Change the step that leaves " + other.job + ", then run the job again from the start"
	}
	place := "The work is in " + filepath.Base(options.Patch)
	if err := keepPatch(ctx, options, base, head, log); err != nil {
		place = "The work could not be saved as a patch: " + firstLine(err.Error(), err)
	} else {
		next += ", or apply the patch in a new clone, look at it and push it"
	}
	return fmt.Errorf("pushed nothing, because %s. %s. %s", firstLine(cause.Error(), cause), place, next)
}

// refuseBranch saves the work of the branch that is checked out, or that of the job's branch when the other
// one has none.
func refuseBranch(ctx context.Context, options PushOptions, base string, cause error, log io.Writer) error {
	other, wrong := errors.AsType[*otherBranchError](cause)
	if !wrong {
		return refuse(ctx, options, base, "HEAD", cause, log)
	}
	head := "HEAD"
	if requireWork(ctx, options.Git, base, head, options.Base) != nil {
		head = branchRefs + other.job
	}
	return refuse(ctx, options, base, head, cause, log)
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
