package jobs

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const twoGates = "checkout spec g1? build g2? deploy"

func stepList(text string) []Step {
	var steps []Step
	for _, name := range strings.Fields(text) {
		plain, gate := strings.CutSuffix(name, "?")
		steps = append(steps, Step{Name: plain, Gate: gate})
	}
	return steps
}

func TestAStartPassesOnlyGatesThatTheWorkCovers(t *testing.T) {
	ok := map[string]*GateLeftOutError{}
	may := func(froms ...string) map[string]*GateLeftOutError {
		answers := map[string]*GateLeftOutError{}
		for _, from := range froms {
			answers[from] = nil
		}
		return answers
	}
	refused := func(answers map[string]*GateLeftOutError, from string, kind GateLeftOut, gate, step string) map[string]*GateLeftOutError {
		answers[from] = &GateLeftOutError{Kind: kind, Gate: gate, Step: step}
		return answers
	}
	const newBefore, newAfter = "checkout spec new? g1? build g2? deploy", "checkout spec g1? new? build g2? deploy"
	for _, test := range []struct {
		name               string
		list, stopped      string
		approved, finished bool
		now                string
		answers            map[string]*GateLeftOutError
	}{
		{"the pipeline did not change", twoGates, "build", false, false, twoGates,
			refused(may("spec", "g1", "build"), "deploy", GateNotApproved, "g2", "")},
		{"the gate where it stopped is approved", twoGates, "g1", true, false, twoGates, may("spec", "g1", "build")},
		{"the gate where it stopped is not approved", twoGates, "g1", false, false, twoGates,
			refused(may("spec", "g1"), "build", GateNotApproved, "g1", "")},
		{"a new gate before the approved one", twoGates, "g1", true, false, newBefore,
			refused(may("new"), "build", PipelineChanged, "new", "new")},
		{"a new gate after the approved one", twoGates, "g1", true, false, newAfter,
			refused(may("new"), "build", PipelineChanged, "new", "new")},
		{"a new step before the gate", twoGates, "build", false, false, "checkout spec draft g1? build g2? deploy",
			refused(may(), "build", PipelineChanged, "g1", "draft")},
		{"the gate has a new name", twoGates, "g1", true, false, "checkout spec g1b? build g2? deploy",
			refused(may("g1b"), "build", PipelineChanged, "g1b", "g1b")},
		{"the step has a new name", twoGates, "build", false, false, "checkout spec g1? compile g2? deploy",
			refused(may("compile"), "build", StepGone, "", "build")},
		{"the approved gate is gone", twoGates, "g1", true, false, "checkout spec build g2? deploy",
			refused(may("build"), "deploy", PipelineChanged, "g2", "build")},
		{"the approved gate is a plain step", twoGates, "g1", true, false, "checkout spec g1 build g2? deploy",
			refused(may("build"), "deploy", PipelineChanged, "g2", "g1")},
		{"a plain step is a gate now", "checkout spec g1 build deploy", "build", false, false, "checkout spec g1? build deploy",
			refused(may("g1"), "build", PipelineChanged, "g1", "g1")},
		{"the gate is earlier now", twoGates, "build", false, false, "checkout g1? spec build g2? deploy",
			refused(may("g1"), "build", PipelineChanged, "g1", "g1")},
		{"a new plain step after the gate", twoGates, "build", false, false, "checkout spec g1? extra build g2? deploy", may("extra", "build")},
		{"a run with no list", "", "build", false, false, twoGates,
			refused(may("spec", "g1"), "build", GateNotApproved, "g1", "")},
		{"a step that is not in the list", twoGates, "other", false, false, twoGates,
			refused(may("spec", "g1"), "build", GateNotApproved, "g1", "")},
		{"a step that is not in the list, after an approval", twoGates, "other", true, false, twoGates,
			refused(may("spec", "g1"), "build", GateNotApproved, "g1", "")},
		{"a gate in the list that the work did not reach", "checkout spec g1? new? build deploy", "g1", true, false, "checkout spec g1? new? build deploy",
			refused(may("new"), "build", GateNotApproved, "new", "")},
		{"a gate that is now before the work", "checkout spec build g1? deploy", "spec", false, false, "checkout g1? spec build deploy",
			refused(may("g1"), "spec", PipelineChanged, "g1", "g1")},
		{"an approval counts only at a gate", twoGates, "build", true, false, "checkout spec g1? build deploy", may("build", "deploy")},
		{"all of the same steps", twoGates, "", false, true, twoGates, may("")},
		{"all, and the last step has a new name", twoGates, "", false, true, "checkout spec g1? build g2? ship", may("")},
		{"all, and no gate is left", twoGates, "", false, true, "checkout spec build deploy", may("")},
		{"all, and a new gate", twoGates, "", false, true, newBefore, refused(ok, "", PipelineChanged, "new", "new")},
		{"all, and a gate at the end", "checkout spec", "", false, true, "checkout spec last?", refused(may(), "", PipelineChanged, "last", "last")},
		{"all, and another step before a gate", twoGates, "", false, true, "checkout spec g1? compile g2? deploy",
			refused(may(), "", PipelineChanged, "g2", "compile")},
		{"all of a run with no list", "", "", false, true, twoGates, refused(may(), "", GateNotApproved, "g1", "")},
		{"all of a run with no list, and no gate", "", "", false, true, "checkout spec deploy", may("")},
	} {
		work := Work{Steps: stepList(test.list), Stopped: test.stopped, Approved: test.approved, Finished: test.finished}
		for from, want := range test.answers {
			err := work.MayStart(stepList(test.now), from)
			var got *GateLeftOutError
			switch {
			case want == nil && err != nil:
				t.Errorf("%s: a start at %q = %#v, want it allowed", test.name, from, err)
			case want != nil && (!errors.As(err, &got) || *got != *want):
				t.Errorf("%s: a start at %q = %#v, want %+v", test.name, from, err, *want)
			}
		}
	}
}

func TestWhatTheWorkWentThrough(t *testing.T) {
	for _, test := range []struct {
		name string
		work Work
		want string
	}{
		{"it stopped at a step", Work{Steps: stepList(twoGates), Stopped: "build"}, "checkout spec g1?"},
		{"it stopped at a gate", Work{Steps: stepList(twoGates), Stopped: "g2"}, "checkout spec g1? build"},
		{"it stopped at an approved gate", Work{Steps: stepList(twoGates), Stopped: "g2", Approved: true}, "checkout spec g1? build g2?"},
		{"it stopped at a step after an approval", Work{Steps: stepList(twoGates), Stopped: "build", Approved: true}, "checkout spec g1?"},
		{"it finished", Work{Steps: stepList(twoGates), Finished: true}, twoGates},
		{"it stopped at an unknown step", Work{Steps: stepList(twoGates), Stopped: "other", Approved: true}, ""},
		{"it stopped at no step", Work{Steps: stepList(twoGates)}, ""},
		{"it has no list", Work{Stopped: "build"}, ""},
	} {
		if got := test.work.WentThrough(); !slices.Equal(got, stepList(test.want)) {
			t.Errorf("%s: it went through %v, want %q", test.name, got, test.want)
		}
	}
}

func TestARefusedStartSaysWhichGateNobodyApproved(t *testing.T) {
	for want, err := range map[string]error{
		`the pipeline changed at step "new" since this job saved its change, and no approval of gate "g1" covers that`: &GateLeftOutError{Kind: PipelineChanged, Gate: "g1", Step: "new"},
		`nobody approved gate "g1" for this change`: &GateLeftOutError{Kind: GateNotApproved, Gate: "g1"},
		`step "build" is no longer in the pipeline`: &GateLeftOutError{Kind: StepGone, Step: "build"},
	} {
		if got := strings.TrimSuffix(err.Error(), "."); !strings.EqualFold(got, want) {
			t.Errorf("the reason is %q, want %q", got, want)
		}
	}
}

func eachPipeline(names string, most int) []string {
	all := []string{"checkout"}
	for from := 0; most > 0; most-- {
		grown := len(all)
		for _, shorter := range all[from:grown] {
			for _, name := range strings.Fields(names) {
				if !strings.Contains(shorter+" ", " "+name+" ") && !strings.Contains(shorter+" ", " "+name+"? ") {
					all = append(all, shorter+" "+name, shorter+" "+name+"?")
				}
			}
		}
		from = grown
	}
	return all
}

func TestNoStartLeavesOutAGateThatTheWorkDoesNotCover(t *testing.T) {
	var lists [][]Step
	for _, text := range eachPipeline("a b c d", 4) {
		plain := strings.ReplaceAll(text, "?", "")
		if strings.HasPrefix("checkout a b c d", plain) {
			lists = append(lists, stepList(text))
		}
	}
	allowed, refused := 0, 0
	for _, text := range eachPipeline("a b c d e", 4) {
		now := stepList(text)
		for _, list := range lists {
			works := map[int]Work{len(list): {Steps: list, Finished: true}}
			for at, step := range list {
				works[at] = Work{Steps: list, Stopped: step.Name}
				if step.Gate {
					checkStarts(t, now, Work{Steps: list, Stopped: step.Name, Approved: true}, at+1, &allowed, &refused)
				}
			}
			for through, work := range works {
				checkStarts(t, now, work, through, &allowed, &refused)
			}
		}
		if t.Failed() {
			return
		}
	}
	if allowed < 100_000 || refused < 100_000 {
		t.Errorf("the search allowed %d starts and refused %d, want many of both", allowed, refused)
	}
}

func checkStarts(t *testing.T, now []Step, work Work, through int, allowed, refused *int) {
	t.Helper()
	earlier := true
	for at := range len(now) + 1 {
		from := ""
		if at < len(now) {
			from = now[at].Name
		}
		covered := true
		for i, step := range now[:at] {
			if step.Gate && (i >= through || !slices.Equal(now[:i+1], work.Steps[:i+1])) {
				covered = false
			}
		}
		may := work.MayStart(now, from) == nil
		switch {
		case may && !covered:
			t.Errorf("%+v may start at %q of %v, which leaves out a gate that it does not cover", work, from, now)
		case !may && covered:
			t.Errorf("%+v may not start at %q of %v, and it covers each gate", work, from, now)
		case may && !earlier:
			t.Errorf("%+v may start at %q of %v, but not at the step before it", work, from, now)
		}
		if earlier = may; may {
			*allowed++
		} else {
			*refused++
		}
	}
}
