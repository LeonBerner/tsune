package factory

import (
	"errors"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

// JobFactory is a pipeline of the person after the repository files filled its work part.
type JobFactory struct {
	// Pipeline names in its Work the steps that look in Files first.
	Pipeline Pipeline
	// Files are the agents and the whole skills that the work steps take from the repository, by their path in .tsune/.
	Files map[string]string
	// Limits are what the steps of the repository have together in each run, and empty if the steps of the person stay.
	Limits WorkLimits
	// Notes are for the output of the job, and each one names a repository file that does not count.
	Notes []string
}

type WorkLimits struct {
	// A nil Budget, or a nil unit of it, sets no limit.
	Budget *runnerv1.Budget
	// Zero means no limit.
	Timeout time.Duration
}

var errNotBuiltYet = errors.New("not built yet")

// WithRepositoryFiles takes the files by their path in .tsune/, and its error names the file but shows no value of it.
func (f *Factory) WithRepositoryFiles(pipeline string, files map[string]string) (JobFactory, error) {
	return JobFactory{}, errNotBuiltYet
}

// Needs also knows the agents of the repository, which Factory.Needs does not.
func (j JobFactory) Needs(part Pipeline) []string { return nil }
