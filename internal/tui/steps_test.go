package tui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

var statesOfSteps = map[string]tsunev1.StepState{
	"to-come": tsunev1.StepState_STEP_STATE_PENDING, "works": tsunev1.StepState_STEP_STATE_RUNNING, "passed": tsunev1.StepState_STEP_STATE_SUCCEEDED,
	"failed": tsunev1.StepState_STEP_STATE_FAILED, "skipped": tsunev1.StepState_STEP_STATE_SKIPPED, "waits": tsunev1.StepState_STEP_STATE_WAITING,
	"approved": tsunev1.StepState_STEP_STATE_APPROVED, "denied": tsunev1.StepState_STEP_STATE_DENIED, "timed-out": tsunev1.StepState_STEP_STATE_TIMED_OUT,
	"cancelled": tsunev1.StepState_STEP_STATE_CANCELLED, "held": tsunev1.StepState_STEP_STATE_HELD, "unknown": tsunev1.StepState_STEP_STATE_UNKNOWN,
	"none": tsunev1.StepState_STEP_STATE_UNSPECIFIED, "newer": 99,
}

func stepsOf(text string) (steps []*tsunev1.StepProgress) {
	for _, one := range strings.Fields(text) {
		name, state, _ := strings.Cut(one, "=")
		step := &tsunev1.StepProgress{Name: name, State: statesOfSteps[state]}
		if took, err := time.ParseDuration(state); err == nil {
			step.State, step.Duration = tsunev1.StepState_STEP_STATE_SUCCEEDED, durationpb.New(took)
		}
		steps = append(steps, step)
	}
	return steps
}

func plainRow(steps []*tsunev1.StepProgress, columns int) (lines []string) {
	for _, line := range stepRow(steps, columns, palette{}) {
		lines = append(lines, strings.TrimRight(styles.ReplaceAllString(line, ""), " "))
	}
	return lines
}

const fourteenSteps = "checkout=4s research=3m20s plan=6m2s approve-plan=approved implement=21m8s unit-tests=2m44s lint=31s browser-tests=7m3s review=4m9s " +
	"revise=5m40s approve-run=waits publish=to-come merge-gate=to-come merge=to-come"

func TestTheRowOfSteps(t *testing.T) {
	const at49, at80 = 45, 76
	for name, test := range map[string]struct {
		columns int
		steps   string
		want    string
	}{
		"all steps fit": {at80, "checkout=4s plan=6m2s check=1h12m approve=waits apply=to-come", `
━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ═════════════  ┄┄┄┄┄┄┄┄┄┄┄┄┄
checkout       plan           check          approve        apply
4s             6m 02s         1h 12m         waits          to come`},
		"a gate at 49 columns": {at49, "checkout=4s plan=6m2s check=1m12s approve-plan=waits apply=to-come publish=to-come", `
━━━━━━━━━━━━━  ═════════════  ┄┄┄┄┄┄┄┄┄┄┄┄┄
3 passed       approve-plan   2 to come
7m 18s         waits`},
		"a pull request at 49 columns": {at49, "checkout=4s implement=8m12s check=2m31s publish=9s merge-gate=1m40s merge=held", `
━━━━━━━━━━━━━  ━━━━━━━━━━━━━  ═════════════
4 passed       merge-gate     merge
10m 56s        1m 40s         held`},
		"a failure at 49 columns": {at49, "checkout=4s implement=11m8s check=failed publish=skipped merge-gate=skipped merge=skipped", `
━━━━━━━━━  ╳╳╳╳╳╳╳╳╳  ┄┄┄┄┄┄┄┄┄  ┄┄┄┄┄┄┄┄┄
2 passed   check      publish    2 skipped
11m 12s    failed     skipped`},
		"14 steps at 49 columns": {at49, fourteenSteps, `
━━━━━━━━━━━━━  ═════════════  ┄┄┄┄┄┄┄┄┄┄┄┄┄
10 passed      approve-run    3 to come
50m 41s        waits`},
		"14 steps at 80 columns": {at80, fourteenSteps, `
━━━━━━━━━━━  ━━━━━━━━━━━  ═══════════  ┄┄┄┄┄┄┄┄┄┄┄  ┄┄┄┄┄┄┄┄┄┄┄  ┄┄┄┄┄┄┄┄┄┄┄
9 passed     revise       approve-run  publish      merge-gate   merge
45m 01s      5m 40s       waits        to come      to come      to come`},
		"a passed step with no time": {at49, "a=passed b=5s c=passed d=5s e=works", `
━━━━━━━━━  ━━━━━━━━━  ━━━━━━━━━  ╍╍╍╍╍╍╍╍╍
2 passed   c          d          e
           passed     5s         works`},
		"steps that alternate": {at49, "a=1s b=skipped c=1s d=skipped e=failed f=skipped", `
·········  ┄┄┄┄┄┄┄┄┄  ╳╳╳╳╳╳╳╳╳  ┄┄┄┄┄┄┄┄┄
3 before   d          e          f
           skipped    failed     skipped`},
		"steps nobody knows": {at49, "a=unknown b=none c=newer d=cancelled e=cancelled f=denied", `
╌╌╌╌╌╌╌╌╌╌╌╌╌  ╌╌╌╌╌╌╌╌╌╌╌╌╌  ╳╳╳╳╳╳╳╳╳╳╳╳╳
3 unknown      2 cancelled    f
                              denied`},
		"a narrow window": {20, "checkout=4s plan=6s approve=waits publish=to-come merge=skipped", `
━━━━━━━━━  ═════════
2 passed   approve
10s        waits`},
		"two steps that matter": {20, "a=failed b=4s c=skipped z=waits", `
·········  ═════════
3 before   z
           waits`},
		"a very narrow window": {16, "checkout=4s implement=timed-out publish=skipped", `
╳╳╳╳╳╳╳╳╳╳╳╳╳╳╳╳
implement
timed out`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := strings.Join(plainRow(stepsOf(test.steps), test.columns), "\n"); got != strings.TrimPrefix(test.want, "\n") {
				t.Errorf("the steps are\n%s\nwant%s", got, test.want)
			}
		})
	}
	if got := stepRow(nil, at49, palette{}); got != nil {
		t.Errorf("a job with no steps has the row %q", got)
	}
}

func TestEachRowOfStepsFitsAndHasTheStepThatMatters(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 919))
	names := []string{"checkout", "plan", "a-very-long-name-of-a-step", "設定ファイルを読む", "merge-gate", ""}
	quiet := []string{"passed", "4s", "95m", "approved", "skipped", "to-come", "cancelled", "unknown", "newer"}
	loud := []string{"waits", "works", "held", "failed", "denied", "timed-out"}
	for range 600 {
		steps := make([]*tsunev1.StepProgress, 1+random.IntN(20))
		for i := range steps {
			steps[i] = stepsOf("x=" + quiet[random.IntN(len(quiet))])[0]
			steps[i].Name = names[random.IntN(len(names))]
		}
		at := random.IntN(len(steps))
		steps[at].Name, steps[at].State = "key", statesOfSteps[loud[random.IntN(len(loud))]]
		for columns := 16; columns <= 130; columns += 1 + random.IntN(9) {
			row := stepRow(steps, columns, palette{})
			if len(row) != stepLines {
				t.Fatalf("%d columns: the row has %d lines", columns, len(row))
			}
			for _, line := range row {
				if width := termtext.Width(styles.ReplaceAllString(line, "")); width > columns || width != termtext.Width(styles.ReplaceAllString(row[0], "")) {
					t.Fatalf("%d columns: a line has %d:\n%s", columns, width, strings.Join(row, "\n"))
				}
			}
			if !slices.Contains(strings.Fields(plainRow(steps, columns)[1]), "key") {
				t.Fatalf("%d columns: the step that matters is not there:\n%s", columns, strings.Join(row, "\n"))
			}
			shown := 0
			for _, mark := range marksIn(steps, columns) {
				shown += mark.steps
			}
			if columns >= 3*leastMark+2*betweenMarks && shown != len(steps) {
				t.Fatalf("%d columns: the row has %d of %d steps:\n%s", columns, shown, len(steps), strings.Join(row, "\n"))
			}
		}
	}
}

func TestTheTimeOfAStep(t *testing.T) {
	for took, want := range map[time.Duration]string{
		0: "under 1s", 400 * time.Millisecond: "under 1s", 4 * time.Second: "4s", 59*time.Second + 600*time.Millisecond: "1m 00s",
		62 * time.Second: "1m 02s", 65 * time.Minute: "1h 05m", 100 * time.Hour: "100h 00m",
	} {
		if got := lasted(took); got != want {
			t.Errorf("%s is %q, want %q", took, got, want)
		}
	}
}

func TestVeryManyStepsDoNotHoldTheScreen(t *testing.T) {
	steps := make([]*tsunev1.StepProgress, 1<<14)
	for i := range steps {
		steps[i] = &tsunev1.StepProgress{Name: fmt.Sprint("step", i), State: tsunev1.StepState(i % 13)}
	}
	start := time.Now()
	stepRow(steps, 200, palette{})
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the row is ready after %s", took)
	}
}
