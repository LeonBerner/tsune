package ship

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

// Git runs git with these arguments in the workspace, writes what it printed
// on stdout to stdout, and returns what it printed on stderr.
type Git func(ctx context.Context, stdout io.Writer, args ...string) (stderr string, err error)

type PushOptions struct {
	Git Git
	Log io.Writer
	// Branch is the branch of the job, and Push sends nothing to another one.
	Branch string
	// Patch is where a push that is rejected or held saves the change, so it is
	// not lost with the workspace. Empty saves nothing.
	Patch string
	// Base is the ref of the base branch in the workspace, or a commit. A step can
	// move the ref, so FetchBase gets the commit that counts from the forge. Without
	// FetchBase, Base counts, which is right only for a commit.
	Base      string
	FetchBase FetchBase
	// Guard checks the change first. Nil checks nothing, which only a test of
	// the push itself does.
	Guard *Guard
	Held  string
	// AllowedBy is who let the held push through. The guard still runs and
	// logs what it finds, and then the change is pushed.
	AllowedBy string
	// Starter is who the pushed commits name as co-author, and Committer the
	// email the job's own commits have.
	Starter   Starter
	Committer string
	// ApprovedGate is the first gate before the step, or empty. A person approved the
	// commits as they are, so Push then changes none and adds none.
	ApprovedGate string
}

const maxReason = 500

type PushRejectedError struct{ Reason string }

func (err *PushRejectedError) Error() string {
	return "GitHub rejected the push: " + err.Reason
}

// A push that is held or fails is an error, so the step and the job fail with
// it. Push first saves the change as a patch against the base branch, so the
// work survives the workspace. When the job's branch moved during the run, Push
// rebases the job's work once and pushes again, but not behind a gate. With no work beyond the base
// branch it changes nothing and returns a NoWorkError.
func Push(ctx context.Context, options PushOptions) error {
	log := options.Log
	if log == nil {
		log = io.Discard
	}
	if options.Branch == "" {
		return errors.New("pushed nothing, because $" + contract.BranchEnv + " does not name the branch of the job")
	}
	options.Base = cmp.Or(options.Base, contract.DefaultBaseRef)
	base, err := currentBase(ctx, options.Base, options.FetchBase, log)
	if err != nil {
		keepPatch(ctx, options, options.Base, "HEAD", log)
		return fmt.Errorf("pushed nothing, because %w", err)
	}
	head, err := jobHead(ctx, options.Git, options.Branch)
	if err != nil {
		return refuseBranch(ctx, options, base, err, log)
	}
	if err := requireWork(ctx, options.Git, base, head, options.Base); err != nil {
		if _, none := errors.AsType[*NoWorkError](err); none {
			return fmt.Errorf("%w, so there is nothing to push", err)
		}
		return fmt.Errorf("pushed nothing, because the work could not be found: %w", err)
	}
	if options.Starter.Known() && options.ApprovedGate == "" {
		// Work is never held back for want of a credit.
		if head, err = creditStarter(ctx, options, head, log); err != nil {
			fmt.Fprintf(log, "tsune: the commits do not name who started the job: %v\n", err)
		}
	}
	if err := guard(ctx, options, base, head, log); err != nil {
		return err
	}
	rejected, moved := send(ctx, options, head, log)
	if moved && options.ApprovedGate != "" {
		keepPatch(ctx, options, base, head, log)
		return fmt.Errorf("pushed nothing, because the branch has commits that gate %q did not show. Run the job again from step %[1]q to keep its change", options.ApprovedGate)
	}
	if moved {
		if rebased, err := rebaseOntoMoved(ctx, options, head, log); err != nil {
			fmt.Fprintf(log, "tsune: the job's work was not rebased: %v\n", err)
		} else {
			head = rebased
			if err := guard(ctx, options, base, head, log); err != nil {
				return err
			}
			rejected, _ = send(ctx, options, head, log)
		}
	}
	if rejected != nil {
		keepPatch(ctx, options, base, head, log)
		return rejected
	}
	return nil
}

// send returns nil when the forge took the push. moved says that it did not
// because the branch has commits that the job does not have.
func send(ctx context.Context, options PushOptions, head string, log io.Writer) (rejected *PushRejectedError, moved bool) {
	fmt.Fprintln(log, "▸ Push the branch")
	// Git takes the ID alone for the name of a ref first.
	stderr, err := options.Git(ctx, io.Discard, "push", "origin", head+"^{commit}:"+branchRefs+options.Branch)
	if stderr != "" {
		fmt.Fprint(log, stderr)
	}
	if err != nil {
		return &PushRejectedError{Reason: pushReason(stderr, err)}, branchMoved(stderr)
	}
	if err := follow(ctx, options.Git, options.Branch); err != nil {
		fmt.Fprintf(log, "tsune: the branch does not follow the one on origin: %v\n", err)
	}
	return nil, false
}

// A change the guard cannot check is not pushed either.
func guard(ctx context.Context, options PushOptions, base, head string, log io.Writer) error {
	if options.Guard == nil {
		return nil
	}
	if options.FetchBase != nil {
		options.Guard.Base = base
	}
	options.Guard.Head = head
	fmt.Fprintln(log, "▸ Check the change before the push")
	findings, err := options.Guard.Findings(ctx)
	if err != nil {
		return refuse(ctx, options, base, head, fmt.Errorf("the change could not be checked: %w", err), log)
	}
	for _, finding := range findings {
		fmt.Fprintln(log, "Push guard: "+finding)
	}
	if len(findings) == 0 {
		return nil
	}
	if options.AllowedBy != "" {
		fmt.Fprintln(log, "Allowed by "+options.AllowedBy)
		return nil
	}
	keepPatch(ctx, options, base, head, log)
	held := heldFindings(findings)
	if err := writePushHeld(options.Held, held); err != nil {
		fmt.Fprintf(log, "tsune: the findings were not saved: %v\n", err)
	}
	return &PushHeldError{Findings: held}
}

func keepPatch(ctx context.Context, options PushOptions, base, head string, log io.Writer) error {
	if options.Patch == "" {
		return errors.New("there is no place for it")
	}
	fmt.Fprintln(log, "▸ Save the change as a patch")
	if err := savePatch(ctx, options, base, head, log); err != nil {
		fmt.Fprintf(log, "tsune: the change was not saved as a patch: %v\n", err)
		return err
	}
	return nil
}

// format-patch skips merge commits. So when the branch has one, the patch is
// instead one commit of everything the branch changed since it forked from the
// base branch. A patch that could not be made in full is removed, so a partial
// one is never taken for the change. So is one that the runner would not keep.
func savePatch(ctx context.Context, options PushOptions, base, head string, log io.Writer) (err error) {
	commits := base + ".." + head
	merges, err := gitOutput(ctx, options.Git, "rev-list", "--merges", "--count", commits)
	if err != nil {
		return err
	}
	if merges != "0" {
		fmt.Fprintf(log, "The branch has merge commits, so the patch is one commit of everything beyond %s.\n", contract.ShownRef(options.Base))
		if commits, err = squash(ctx, options.Git, base, head); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(options.Patch, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(options.Patch)
		}
	}()
	stderr, err := options.Git(ctx, file, "format-patch", "--ignore-submodules=none", "--stdout", commits)
	if err != nil {
		return errors.New(firstLine(stderr, err))
	}
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return fmt.Errorf("the branch has no commits beyond %s", contract.ShownRef(options.Base))
	}
	if info.Size() > runnerv1.MaxPatchBytes {
		return fmt.Errorf("it is larger than %d MiB", runnerv1.MaxPatchBytes>>20)
	}
	return nil
}

// squash makes one commit whose parent is where head forked from base and whose
// tree is head's. So merge resolutions are in it. Its author and
// committer are head's author, so it needs no identity configured.
func squash(ctx context.Context, git Git, base, head string) (string, error) {
	fork, err := gitOutput(ctx, git, "merge-base", base, head)
	if err != nil {
		return "", err
	}
	message, err := gitOutput(ctx, git, "log", "--reverse", "--no-merges", "--format=%B", base+".."+head)
	if err != nil {
		return "", err
	}
	if message == "" {
		if message, err = gitOutput(ctx, git, "log", "-1", "--format=%B", head); err != nil {
			return "", err
		}
	}
	author, err := gitOutput(ctx, git, "log", "-1", "--format=%an%x00%ae", head)
	if err != nil {
		return "", err
	}
	name, email, _ := strings.Cut(author, "\x00")
	commit, err := gitOutput(ctx, git, "-c", "user.name="+name, "-c", "user.email="+email,
		"commit-tree", head+"^{tree}", "-p", fork, "-m", message)
	if err != nil {
		return "", err
	}
	return fork + ".." + commit, nil
}

func gitOutput(ctx context.Context, git Git, args ...string) (string, error) {
	var stdout strings.Builder
	stderr, err := git(ctx, &stdout, args...)
	if err != nil {
		return "", errors.New(firstLine(stderr, err))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func firstLine(stderr string, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n"); line != "" {
		return line
	}
	return err.Error()
}

// git's closing "failed to push some refs" says nothing new, so pushReason
// leaves it out.
func pushReason(stderr string, err error) string {
	var refused, said []string
	for line := range strings.Lines(stderr) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "!"):
			refused = append(refused, line)
		case strings.HasPrefix(line, "error: failed to push some refs"):
		case strings.HasPrefix(line, "remote:"):
			if strings.TrimSpace(strings.TrimPrefix(line, "remote:")) != "" {
				said = append(said, line)
			}
		case strings.HasPrefix(line, "error:"), strings.HasPrefix(line, "fatal:"):
			said = append(said, line)
		}
	}
	reason := strings.Join(append(refused, said...), "; ")
	if reason == "" {
		reason = firstLine(stderr, err)
	}
	if len(reason) > maxReason {
		reason = strings.ToValidUTF8(reason[:maxReason], "") + "…"
	}
	return reason
}
