package jobs_test

import "github.com/LeonBerner/tsune/internal/jobs"

var heldPushRunMoves = []move{
	{"a person allows the held push that they read", always(func(jobs.Job) jobs.Event {
		return jobs.RunAgain{By: "ana", Touch: jobs.TouchRerun, FromStep: heldStep, CheckpointRun: "run", AllowHeldPush: true, ReadRun: "run"}
	})},
	{"a person allows the held push from the page of an earlier run", always(func(jobs.Job) jobs.Event {
		return jobs.RunAgain{By: "ana", Touch: jobs.TouchRerun, FromStep: heldStep, CheckpointRun: "run", AllowHeldPush: true, ReadRun: earlierRun}
	})},
	{"a person allows the held push with the change of an earlier run", always(func(jobs.Job) jobs.Event {
		return jobs.RunAgain{By: "ana", Touch: jobs.TouchRerun, FromStep: heldStep, CheckpointRun: earlierRun, AllowHeldPush: true, ReadRun: "run"}
	})},
}

func mustRefuseHeldPush(held *jobs.PushHeld, allows jobs.RunAgain) string {
	switch {
	case held == nil || held.Step != allows.FromStep:
		return "allowing a push that was not held at its step"
	case allows.ReadRun == "":
		return "allowing a push with no word of the run whose findings the person read"
	case held.Run != allows.ReadRun:
		return "allowing the push of another run than the one whose findings the person read"
	case held.Run != allows.CheckpointRun:
		return "allowing the push with the change of another run than the one whose push was held"
	}
	return ""
}
