package engine

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/platform/markdown"
	"github.com/LeonBerner/tsune/internal/platform/mask"
)

const tsuneFolder = ".tsune"

// repositoryReadTimeout is for all calls of one read together.
const repositoryReadTimeout = 2 * time.Minute

const unansweredRetry = 30 * time.Second

// owesFiles says that no run of the job can start before Tsune read the files of its repository.
func (e *Engine) owesFiles(job record.Job) bool {
	return job.RepositoryFiles == "" && e.forges() != nil && e.Snapshots != nil
}

// takeRepositoryFiles gives the job with the files of its repository. Only the workflow of the job calls it, because it waits for
// the forge. If the job changed meanwhile, it gives a job that still owes its files, and the next look reads again.
func (e *Engine) takeRepositoryFiles(ctx context.Context, job record.Job) (record.Job, error) {
	if _, waits := e.waitsToRetry(job); waits || !e.owesFiles(job) {
		return job, nil
	}
	files, commit, err := e.readRepository(ctx, job.Repo)
	if ctx.Err() != nil {
		return job, ctx.Err()
	}
	if err != nil {
		fmt.Fprintf(e.Log, "tsune: job %s: read the files of %s: %q\n", job.ID, job.Repo, withoutLogins(mask.MaskSecrets(err.Error())))
		return e.notRead(ctx, job, unreadReason(err), unanswered(err))
	}
	snapshot, err := e.Snapshots.ForRepository(files)
	if err != nil {
		return e.notRead(ctx, job, err.Error(), false)
	}
	taken, err := e.Store.KeepRepositoryFiles(ctx, job, snapshot, commit)
	if errors.Is(err, jobs.ErrNotWorking) || errors.Is(err, jobs.ErrNoRunDue) {
		return job, nil
	}
	return taken, err
}

// notRead goes on with the files that another server kept meanwhile, if there are some. If a later try can help, the job still owes
// its files after it.
func (e *Engine) notRead(ctx context.Context, job record.Job, reason string, tryLater bool) (record.Job, error) {
	now, err := e.Store.Job(ctx, job.ID)
	if err != nil {
		return job, err
	}
	if now.RepositoryFiles != "" {
		return now, nil
	}
	reason = "Tsune could not read the agents, skills and pipelines of " + job.Repo + ": " + reason
	if tryLater {
		return job, e.Store.FilesUnanswered(ctx, job, reason)
	}
	return job, &cannotRunError{jobs.Sentence(reason)}
}

// readRepository gives the files by their path in .tsune/. The first call finds the commit, and the others read that one.
func (e *Engine) readRepository(ctx context.Context, repo string) (map[string]string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, repositoryReadTimeout)
	defer cancel()
	host, ref, err := e.forges().Resolve(repo)
	if err != nil {
		return nil, "", forge.Classify(forge.Permanent, err)
	}
	access, err := host.Access(ctx, ref)
	if err != nil {
		return nil, "", errors.Join(ctx.Err(), err)
	}
	files, commit := map[string]string{}, branchRefs+access.DefaultBranch
	for _, folder := range factory.RepositoryFolders() {
		at, found, err := host.Folder(ctx, ref, commit, tsuneFolder+"/"+folder)
		if err != nil {
			return nil, "", errors.Join(ctx.Err(), err)
		}
		commit = at
		for name, content := range found {
			files[folder+"/"+name] = string(content)
		}
	}
	return files, commit, nil
}

// unanswered tells a forge that gives no answer, which a later try can change, from an answer that Tsune cannot use.
func unanswered(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || !forge.IsPermanent(err)
}

// unreadReason shows no text of the forge, because that can have a token or an address with a login.
func unreadReason(err error) string {
	path, ofPath := errors.AsType[*forge.PathError](err)
	switch {
	case errors.Is(err, forge.ErrNoForge):
		return forge.ErrNoForge.Error()
	case forge.KindOf(err) == forge.RateLimited:
		return "the forge got too many requests"
	case errors.Is(err, context.DeadlineExceeded):
		return "the forge did not answer"
	case unanswered(err):
		return "the forge did not answer or did not take the login of Tsune"
	case ofPath:
		return path.Text(markdown.Code)
	case forge.IsNotFound(err):
		return "the forge found no default branch. Either the repository has no commit yet, or Tsune has no access to it"
	}
	return "the forge refused. Check that Tsune has access to the repository"
}

var loginInAddress = regexp.MustCompile(`://[^/\s]*@`)

func withoutLogins(text string) string {
	return loginInAddress.ReplaceAllLiteralString(text, "://"+mask.SecretMask+"@")
}
