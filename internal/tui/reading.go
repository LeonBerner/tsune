package tui

import (
	"slices"

	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

// reading is what the question said when the person started to read it. An answer counts only for that.
type reading struct {
	job    *tsunev1.Job
	page   *tsunev1.GetJobResponse
	change *tsunev1.GetGateChangeResponse
	// changed stays true when the old question comes back, because the person perhaps read the one between.
	changed bool
}

// comparesReading takes each part when it first shows, because the server gives them one after the other.
func (s state) comparesReading() state {
	if !s.reads {
		return s
	}
	if s.reading.job == nil {
		s.reading.job = s.open
	}
	if s.reading.page == nil {
		s.reading.page = s.page
	}
	if s.reading.change == nil {
		s.reading.change = s.changeRead
	}
	s.reading.changed = s.reading.changed || !hasSameTexts(s.open, s.reading.job) || !hasSameEffect(s.page.GetJob(), s.reading.page.GetJob())
	return s
}

// isStillRead compares the last read before an answer with all that the person read.
func (s state) isStillRead(asked Question) bool {
	return !s.reading.changed && s.shows(asked.Page().GetJob()) && proto.Equal(asked.Change(), s.reading.change)
}

// shows compares each text that a person decides about, because a server can give a new one for the same run.
func (s state) shows(job *tsunev1.Job) bool {
	return job.GetId() == s.open.GetId() && s.showsTextOf(job) && hasSameEffect(job, s.page.GetJob())
}

// showsTextOf compares only what a list of jobs has too.
func (s state) showsTextOf(job *tsunev1.Job) bool {
	return jobwords.QuestionOf(job) == jobwords.QuestionOf(s.open) && hasSameTexts(job, s.open)
}

func hasSameTexts(one, other *tsunev1.Job) bool {
	return one.GetGate().GetMessage() == other.GetGate().GetMessage() && one.GetGate().GetDetails() == other.GetGate().GetDetails()
}

func hasSameEffect(one, other *tsunev1.Job) bool {
	now, before := one.GetGate(), other.GetGate()
	return now.GetSendBackTo() == before.GetSendBackTo() && now.GetApprovalRefused() == before.GetApprovalRefused() &&
		slices.EqualFunc(now.GetTriggers(), before.GetTriggers(), func(one, other *tsunev1.GateTrigger) bool { return proto.Equal(one, other) })
}
