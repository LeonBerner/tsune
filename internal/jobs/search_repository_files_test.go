package jobs_test

import (
	"fmt"

	"github.com/LeonBerner/tsune/internal/jobs"
)

const filesHash = "files"

var repositoryFilesMoves = []move{
	{"Tsune reads the files of the repository", always(func(jobs.Job) jobs.Event {
		return jobs.FilesRead{Hash: filesHash, Commit: "tip"}
	})},
	{"Tsune reads the files of the repository and gives no hash", always(func(jobs.Job) jobs.Event {
		return jobs.FilesRead{Commit: "tip"}
	})},
}

func mustRefuseFiles(job jobs.Job, e jobs.FilesRead) string {
	switch {
	case job.RepositoryFiles != "":
		return "while it has files"
	case e.Hash == "":
		return "with no hash"
	}
	return ""
}

func keepsFiles(s step) string {
	if s.err != nil {
		return ""
	}
	before, after := s.from.job.RepositoryFiles, s.next.RepositoryFiles
	want := before
	if read, ok := s.event.(jobs.FilesRead); ok {
		want = read.Hash
	} else if startsOver(s) && !s.from.job.Eval {
		want = ""
	}
	if after != want {
		return fmt.Sprintf("%q left a job with the files %q, not %q", s.event, after, want)
	}
	return ""
}

// startsOver is a rerun that a person asked for with no step named. PR Steward and a review bot ask for the others.
func startsOver(s step) bool {
	switch e := s.event.(type) {
	case jobs.RunAgain:
		return e.FromStep == ""
	case jobs.StewardRequeue:
		return false
	case jobs.PRComments:
		return !e.Bot && isRerun(s)
	}
	return isRerun(s)
}

func readsFilesAgain(s step) bool {
	return s.err == nil && startsOver(s) && s.from.job.RepositoryFiles != "" && s.next.RepositoryFiles == ""
}
