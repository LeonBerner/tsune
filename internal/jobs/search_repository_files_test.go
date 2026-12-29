package jobs_test

import (
	"fmt"
	"reflect"
	"time"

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
	{"the forge gives no answer about the files", always(func(jobs.Job) jobs.Event { return silence })},
	{"the forge gives no answer about the files for 10 minutes", func(job jobs.Job, now time.Time) (jobs.Event, time.Time) {
		if job.UnansweredSince == nil {
			return nil, now
		}
		return silence, job.UnansweredSince.Add(10 * time.Minute)
	}},
}

var silence = jobs.FilesUnanswered{Reason: "The forge did not answer."}

func waitedLongEnough(job jobs.Job, now time.Time) bool {
	return job.UnansweredSince != nil && !now.Before(job.UnansweredSince.Add(10*time.Minute))
}

func mustRefuseSilence(job jobs.Job, now time.Time) string {
	switch {
	case job.RepositoryFiles != "":
		return "while it has files"
	case job.UnansweredSince != nil && !waitedLongEnough(job, now):
		return "before 10 minutes are over"
	}
	return ""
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

// withFiles is the step again for a job that has files, which waits for none. The search itself only has jobs with none.
func withFiles(s step) step {
	s.from.job.RepositoryFiles, s.from.job.UnansweredSince = filesHash, nil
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
	if _, ok := s.event.(jobs.FilesUnanswered); ok {
		if s.from.job.State == working && (s.next.State == failed) != waitedLongEnough(s.from.job, s.now) {
			return fmt.Sprintf("%q left a %s job that waits since %v at %v", s.event, s.next.State, s.from.job.UnansweredSince, s.now)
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
	held.next.RepositoryFiles, s.next.UnansweredSince = "", nil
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
