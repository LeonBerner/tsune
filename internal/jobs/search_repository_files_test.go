package jobs_test

import (
	"fmt"
	"reflect"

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

// withFiles is the step again for a job that has files. The search itself only has jobs with none: see shape.
func withFiles(s step) step {
	s.from.job.RepositoryFiles = filesHash
	s.next, s.effects, s.err = jobs.Decide(s.from.job, s.event, s.now)
	return s
}

func keepsFiles(s step) string {
	held := withFiles(s)
	if read, ok := s.event.(jobs.FilesRead); ok {
		if s.err == nil && s.next.RepositoryFiles != read.Hash {
			return fmt.Sprintf("%q left a job with the files %q, not %q", s.event, s.next.RepositoryFiles, read.Hash)
		}
		return legalStep(held)
	}
	want := filesHash
	if s.err == nil && startsOver(s) && !s.from.job.Eval {
		want = ""
	}
	switch {
	case s.next.RepositoryFiles != "":
		return fmt.Sprintf("%q gave a job the files %q", s.event, s.next.RepositoryFiles)
	case held.next.RepositoryFiles != want:
		return fmt.Sprintf("%q left a job with the files %q, not %q", s.event, held.next.RepositoryFiles, want)
	}
	held.next.RepositoryFiles = ""
	if !reflect.DeepEqual(held.next, s.next) || !reflect.DeepEqual(held.effects, s.effects) || !reflect.DeepEqual(held.err, s.err) {
		return fmt.Sprintf("%q does something else to a job because it has files", s.event)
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
	return s.err == nil && startsOver(s) && withFiles(s).next.RepositoryFiles == ""
}
