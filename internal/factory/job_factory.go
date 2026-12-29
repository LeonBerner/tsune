package factory

import (
	"errors"
	"strings"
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

// Needs is about a part of the pipeline of the job, such as its merge gate run.
func (j JobFactory) Needs(part Pipeline) []string { return j.Pipeline.factory.Needs(part) }

// WithRepositoryFiles takes the files by their path in .tsune/, and its error names the file but shows no value of it.
func (f *Factory) WithRepositoryFiles(pipeline string, files map[string]string) (JobFactory, error) {
	person, ok := f.Pipeline(pipeline)
	if !ok {
		return JobFactory{}, errors.New("the pipeline " + shown(pipeline) + " is not in the factory")
	}
	if err := checkRepositorySize("the agents, skills and pipelines in .tsune/", files, MaxRepositoryFiles); err != nil {
		return JobFactory{}, err
	}
	work := newWorkFiller(f, person, files)
	job := work.job()
	if len(work.found.first) > 0 {
		return JobFactory{}, errors.New(strings.Join(work.found.lines("problems"), "\n"))
	}
	job.Notes = work.notes()
	return job, nil
}
