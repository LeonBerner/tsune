package jobs

import (
	"fmt"
	"time"
)

const unansweredLimit = 10 * time.Minute

// FilesFailAt is nil for a job that does not wait for the forge. The first read that ends at this time or later with no answer fails the job.
func (j Job) FilesFailAt() *time.Time {
	if j.UnansweredSince == nil {
		return nil
	}
	at := j.UnansweredSince.Add(unansweredLimit)
	return &at
}

func filesUnanswered(job Job, e FilesUnanswered, now time.Time) (Job, []Effect) {
	if job.UnansweredSince == nil {
		job.UnansweredSince, job.UpdatedAt = &now, now
		return job, nil
	}
	waited := formatDuration(now.Sub(*job.UnansweredSince))
	message := fmt.Sprintf("%s Tsune tried again for %s. Run the job again later.", Sentence(e.Reason), waited)
	next, effects := move(job, change{state: Failed, message: message}, now, false)
	return next, withNotice(next, effects)
}
