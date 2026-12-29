package engine_test

import (
	"maps"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
)

var underRace bool

type approval struct {
	saw map[string]bool
	at  int
}

type savedWork struct {
	ran       map[string]int
	approvals map[string]approval
	pipeline  int
}

func (w savedWork) clone() savedWork {
	return savedWork{ran: maps.Clone(w.ran), approvals: maps.Clone(w.approvals), pipeline: w.pipeline}
}

type loadedPipeline struct {
	steps   []string
	work    []string
	factory *factory.Factory
}

// with has no steps when a step of the repository has the name of a step outside the work part.
func (p loadedPipeline) with(repository []string) []string {
	if len(repository) == 0 {
		return p.steps
	}
	var joined []string
	for _, step := range p.steps {
		switch at := slices.Index(p.work, step); {
		case at == 0:
			joined = append(joined, repository...)
		case at < 0 && slices.Contains(repository, stepName(step)):
			return nil
		case at < 0:
			joined = append(joined, step)
		}
	}
	return joined
}

func (p loadedPipeline) hasGate() bool {
	return slices.ContainsFunc(p.steps, func(step string) bool { return strings.HasSuffix(step, "?") })
}

var repositoriesOfTheWalk = [][]string{nil, {"draft", "polish"}, {"compile"}, {"spec"}, {"spec", "draft"}, {"build"}, {"new"}, {"polish", "g1b"}}

type walk struct {
	*testing.T
	e         *engine.Engine
	job       record.Job
	r         *rand.Rand
	pipelines []loadedPipeline
	changes   bool
	hasFiles  bool
	files     string
	ofFiles   []string
	now       int
	clock     int
	work      map[string]savedWork
	kept      string
	counts    map[string]int
	log       []string
}

func (w *walk) steps() []string { return w.pipelines[w.now].with(w.ofFiles) }

func (w *walk) note(event string) { w.log = append(w.log, event) }

func (w *walk) wrong(format string, args ...any) {
	w.Helper()
	w.Errorf("%s: "+format, append([]any{strings.Join(w.log, ", ")}, args...)...)
}

func (w *walk) use(pipeline int) {
	w.now = pipeline
	w.note("now " + strings.Join(w.pipelines[pipeline].steps, " "))
	reload(w.e, w.pipelines[pipeline].factory, time.Hour, "bot-one")
}

func (w *walk) maybeChange(one int) {
	if w.changes && w.r.IntN(one) == 0 {
		w.use(w.r.IntN(len(w.pipelines)))
	}
}

func (w *walk) changeToAMisfit() {
	for _, pipeline := range w.r.Perm(len(w.pipelines)) {
		if w.pipelines[pipeline].with(w.ofFiles) == nil {
			w.use(pipeline)
			return
		}
	}
}

func (w *walk) savedSHA() string {
	w.Helper()
	_, checkpoint, err := w.e.Store.LatestCheckpoint(w.Context(), w.job.ID)
	if err != nil {
		return ""
	}
	return checkpoint.HeadSHA
}

func (w *walk) tell(s orchestrator.Signal, what string) {
	w.Helper()
	w.note(what)
	if _, err := w.e.Signal(w.Context(), w.job.ID, s); err != nil {
		w.wrong("Tsune refuses what it offered: %v", err)
	}
}

func (w *walk) runAgainFromTheFirstStep() {
	w.Helper()
	w.tell(orchestrator.Rerun{By: "alice"}, "run again")
	w.files, w.ofFiles = "", nil
}

func (w *walk) takeFiles() {
	w.Helper()
	w.ofFiles = repositoriesOfTheWalk[w.r.IntN(len(repositoriesOfTheWalk))]
	for !w.changes && w.steps() == nil {
		w.ofFiles = repositoriesOfTheWalk[w.r.IntN(len(repositoriesOfTheWalk))]
	}
	files := map[string]string{}
	if len(w.ofFiles) > 0 {
		steps := make([]string, len(w.ofFiles))
		for i, name := range w.ofFiles {
			steps[i] = "{name: " + name + ", agent: worker}"
		}
		files[repositoryPipeline] = repositorySteps(steps...)
	}
	w.note("take the steps " + strings.Join(w.ofFiles, " "))
	w.files = takeFiles(w.T, w.e, w.job, files).RepositoryFiles
}

func (w *walk) step(got record.Job) bool {
	w.Helper()
	if got.RepositoryFiles != w.files {
		w.wrong("the job holds the files %q, want %q", got.RepositoryFiles, w.files)
	}
	switch got.State {
	case jobs.Waiting:
		w.answer(got)
	case jobs.Failed:
		w.runAgain(got)
	case jobs.Working:
		w.start(got)
	default:
		return false
	}
	return !w.Failed()
}

func (w *walk) answer(got record.Job) {
	w.Helper()
	if sha := w.savedSHA(); sha != w.kept {
		w.wrong("the job waits with the change %q, want %q", sha, w.kept)
	}
	if w.changes && w.r.IntN(4) == 0 {
		w.changeToAMisfit()
	}
	answers := answersOf(w.T, w.e, w.job)
	if w.steps() == nil && answers.ApprovalRefused == "" {
		w.wrong("an approval counts, and the files of the job do not fit")
	}
	if answers.ApprovalRefused != "" {
		w.counts["refused approvals"]++
		if !w.changes {
			w.wrong("an approval is refused with no change of the pipeline: %s", answers.ApprovalRefused)
		}
		if _, err := w.e.Signal(w.Context(), w.job.ID, orchestrator.ApproveGate{By: "alice"}); err == nil {
			w.wrong("an approval counts that Tsune said it refuses")
		}
	}
	switch {
	case answers.ApprovalRefused == "" && (answers.SendBackTo == "" || w.r.IntN(3) > 0):
		w.clock++
		saw := map[string]bool{}
		for step := range w.work[w.kept].ran {
			saw[step] = true
		}
		w.work[w.kept].approvals[got.Gate.Step] = approval{saw: saw, at: w.clock}
		w.tell(orchestrator.ApproveGate{By: "alice"}, "approve "+got.Gate.Step)
	case w.steps() == nil && w.r.IntN(2) == 0:
		w.counts["files that no longer fit at a gate"]++
		if answers.SendBackTo != "" {
			w.wrong("the job can go back to %q, and its files do not fit", answers.SendBackTo)
		}
		w.tell(orchestrator.DenyGate{By: "alice"}, "deny "+got.Gate.Step)
		w.kept = w.savedSHA()
		w.runAgainFromTheFirstStep()
	case answers.SendBackTo != "":
		w.tell(orchestrator.SendBackGate{By: "alice", Message: "No."}, "send back to "+answers.SendBackTo)
		if next := reloaded(w.T, w.e, w.job); next.ResumeFromStep != answers.SendBackTo {
			w.wrong("the job goes back to %q, want %q", next.ResumeFromStep, answers.SendBackTo)
		}
	default:
		w.counts["approvals that need the pipeline back"]++
		w.use(w.work[w.kept].pipeline)
		if again := answersOf(w.T, w.e, w.job); again.ApprovalRefused != "" {
			w.wrong("with the pipeline back, an approval is refused: %s", again.ApprovalRefused)
		}
	}
}

var namedStep = regexp.MustCompile(`Run the job again from step "([^"]+)" to keep its change\.`)

func (w *walk) runAgain(got record.Job) {
	w.Helper()
	sha := w.savedSHA()
	if sha != w.kept {
		w.counts["lost work"]++
		w.wrong("the failed job has the change %q, want %q", sha, w.kept)
	}
	answers := answersOf(w.T, w.e, w.job)
	text := lastMessage(w.T, w.e, w.job.ID)
	named := namedStep.FindStringSubmatch(text)
	switch {
	case named != nil && len(w.log) > 0 && strings.HasPrefix(w.log[len(w.log)-1], "stopped"):
		w.counts["stops that name a step"]++
		if !slices.Contains(answers.RerunSteps, named[1]) || answers.RerunFrom != named[1] {
			w.wrong("the job says %q, and it can run again from %q of %v", text, answers.RerunFrom, answers.RerunSteps)
		}
		w.tell(orchestrator.Rerun{By: "alice", FromStep: named[1]}, "run again from "+named[1])
		return
	case strings.Contains(text, "without its saved change") && len(answers.RerunSteps) != 0:
		w.wrong("the job says %q, and it can run again from %v", text, answers.RerunSteps)
	}
	if (answers.RerunFrom == "") != (len(answers.RerunSteps) == 0) || answers.RerunFrom != "" && !slices.Contains(answers.RerunSteps, answers.RerunFrom) {
		w.wrong("the job runs again from %q, and Tsune offers %v", answers.RerunFrom, answers.RerunSteps)
	}
	for _, step := range answers.RerunSteps {
		if stepAt(w.steps(), step) < 0 {
			w.wrong("the job can run again from %s, and it has the steps %v", step, w.steps())
		}
	}
	for _, step := range w.steps() {
		if slices.Contains(answers.RerunSteps, stepName(step)) {
			continue
		}
		if _, err := w.e.Signal(w.Context(), w.job.ID, orchestrator.Rerun{By: "alice", FromStep: stepName(step)}); err == nil {
			w.wrong("the job runs again from %s, and Tsune offered only %v", step, answers.RerunSteps)
			return
		}
	}
	if len(answers.RerunSteps) == 0 {
		w.counts["reruns from the first step"]++
		w.runAgainFromTheFirstStep()
		return
	}
	from := answers.RerunSteps[w.r.IntN(len(answers.RerunSteps))]
	w.tell(orchestrator.Rerun{By: "alice", FromStep: from}, "run again from "+from)
}

func (w *walk) stopped(where string) {
	w.Helper()
	w.counts["stops "+where]++
	w.note("stopped " + where)
	if !w.changes {
		w.wrong("the job stops with no change of the pipeline: %s", lastMessage(w.T, w.e, w.job.ID))
	}
	if got := reloaded(w.T, w.e, w.job); got.State != jobs.Failed {
		w.wrong("the job is %s with no run", got.State)
	}
}

func (w *walk) start(got record.Job) {
	w.Helper()
	w.maybeChange(6)
	later(w.e, time.Minute)
	if w.hasFiles && w.files == "" {
		w.takeFiles()
	}
	queueRuns(w.T, w.e)
	if state(w.T, w.e, w.job.ID) == jobs.Failed {
		w.stopped("when the run is made")
		return
	}
	if w.steps() == nil {
		w.wrong("a run is made, and the files of the job do not fit")
		return
	}
	queued := w.now
	from := ""
	if got.ResumeCheckpointRun != "" {
		from = "sha-" + got.ResumeCheckpointRun
	}
	w.maybeChange(6)
	run := assign(w.T, w.e)
	if run == nil {
		w.kept = from
		if queued == w.now {
			w.wrong("a run is refused with the pipeline that it was queued with")
		}
		w.stopped("at the claim")
		return
	}
	w.checkSteps(run, w.pipelines[queued])
	w.checkClaim(run)
	w.checkStart(run, from, queued)
	if !w.Failed() {
		w.maybeChange(6)
		w.end(run)
	}
}

func (w *walk) checkSteps(run *runnerv1.RunRequest, of loadedPipeline) {
	w.Helper()
	want := slices.Clone(of.with(w.ofFiles))
	for i, step := range want {
		want[i] = stepName(step)
	}
	if got := stepList(run); got != strings.Join(want, " ") {
		w.wrong("the run has the steps %s, want %s", got, strings.Join(want, " "))
	}
	var ofRepository []string
	if run.RepositoryWork != nil {
		w.counts["runs with steps of a repository"]++
		ofRepository = run.RepositoryWork.Steps
	}
	if !slices.Equal(ofRepository, w.ofFiles) {
		w.wrong("the runner takes %v for the steps of the repository, want %v", ofRepository, w.ofFiles)
	}
	person := of.factory.Pipelines["default"]
	for _, step := range person.Steps {
		if at := stepOf(run, step.Name); !slices.Contains(of.work, step.Name) && (at < 0 || !reflect.DeepEqual(run.Steps[at], person.EffectiveStep(step))) {
			w.wrong("the run changes step %s of the person", step.Name)
		}
	}
}

func (w *walk) checkClaim(run *runnerv1.RunRequest) {
	w.Helper()
	if w.steps() == nil && w.pipelines[w.now].hasGate() {
		w.wrong("a run of %s starts, and the files of the job do not fit now", stepList(run))
	}
	for i, gate := range w.steps() {
		if !strings.HasSuffix(gate, "?") {
			continue
		}
		at := stepOf(run, stepName(gate))
		if at < 0 || run.Steps[at].Gate == nil {
			w.counts["gates left out"]++
			w.wrong("a run of %s starts without gate %s of now", stepList(run), gate)
			continue
		}
		for _, before := range w.steps()[:i] {
			if other := stepOf(run, stepName(before)); other < 0 || other > at {
				w.wrong("a run of %s starts, and gate %s of now has %s before it", stepList(run), gate, before)
			}
		}
	}
}

func (w *walk) checkStart(run *runnerv1.RunRequest, from string, pipeline int) {
	w.Helper()
	w.counts["starts"]++
	w.note("start at " + run.ResumeFromStep)
	work := savedWork{ran: map[string]int{}, approvals: map[string]approval{}}
	sha := ""
	if run.Checkpoint != nil {
		sha = run.Checkpoint.HeadSHA
	}
	if (run.ResumeFromStep != "") != (sha != "") || sha != from {
		w.counts["lost work"]++
		w.wrong("the run starts at %q with the change %q, want %q", run.ResumeFromStep, sha, from)
	}
	at := 0
	if run.ResumeFromStep != "" {
		w.counts["starts from a step"]++
		work = w.work[sha].clone()
		at = stepOf(run, run.ResumeFromStep)
		for i := at - 1; i >= 0 && run.Steps[i].Gate == nil; i-- {
			if name := run.Steps[i].Name; work.ran[name] == 0 {
				work.ran[name] = w.clock
			}
		}
		for i, step := range run.Steps[:at] {
			if step.Gate != nil && !approvedFor(work, run.Steps[:i], step.Name) {
				w.counts["gates left out"]++
				w.wrong("a run of %s starts at %s, and nobody approved gate %s for its change", stepList(run), run.ResumeFromStep, step.Name)
			}
		}
	}
	work.pipeline = pipeline
	w.work["sha-"+run.RunID] = work
	w.kept = sha
}

func approvedFor(work savedWork, before []runnerv1.Step, gate string) bool {
	given, ok := work.approvals[gate]
	for _, step := range before {
		if step.Gate == nil && step.Name != "checkout" && (!given.saw[step.Name] || work.ran[step.Name] > given.at) {
			ok = false
		}
	}
	return ok
}

func (w *walk) end(run *runnerv1.RunRequest) {
	w.Helper()
	work, first := w.work["sha-"+run.RunID], max(0, stepOf(run, run.ResumeFromStep))
	last := first
	for last < len(run.Steps)-1 && run.Steps[last].Gate == nil {
		last++
	}
	if w.r.IntN(2) == 0 {
		last = first + w.r.IntN(last-first+1)
	}
	if first > 0 && w.r.IntN(15) == 0 {
		w.note("fail at checkout")
		failsAt(w.T, w.e, run, "checkout", saveNothing)
		return
	}
	for _, step := range run.Steps[first : last+1] {
		if step.Gate == nil {
			w.clock++
			work.ran[step.Name] = w.clock
		}
	}
	end := run.Steps[last]
	early := last <= stepOf(run, "checkout")
	switch {
	case end.Gate != nil:
		w.note("wait at " + end.Name)
		waitsAt(w.T, w.e, run, end.Name)
	case early:
		w.note("fail at " + end.Name)
		failsAt(w.T, w.e, run, end.Name, saveNothing)
		return
	case w.r.IntN(4) == 0:
		w.note("lost runner")
		loseRunner(w.T, w.e, run)
		return
	case w.r.IntN(4) == 0:
		w.note("fail at " + end.Name + " and save nothing")
		failsAt(w.T, w.e, run, end.Name, saveNothing)
		return
	case w.r.IntN(3) == 0:
		w.note("usage limit at " + end.Name)
		failsAt(w.T, w.e, run, end.Name, usageLimit(w.e, 30*time.Second))
		later(w.e, time.Hour)
	default:
		w.note("fail at " + end.Name)
		failsAt(w.T, w.e, run, end.Name)
	}
	w.kept = "sha-" + run.RunID
}

func saveNothing(c *runnerv1.Completion) { c.Checkpoint = nil }

func workPartOf(steps []string) []string {
	outside := func(step string) bool {
		return strings.HasSuffix(step, "?") || strings.HasSuffix(step, "!") || slices.Contains([]string{"setup", "checkout", "deploy"}, step)
	}
	first := slices.IndexFunc(steps, func(step string) bool { return !outside(step) })
	return steps[first : first+slices.IndexFunc(steps[first:], outside)]
}

func TestNoOrderOfEventsLeavesOutAGateOrLosesSavedWork(t *testing.T) {
	var pipelines []loadedPipeline
	for _, steps := range []string{
		bothGates, newGate,
		"checkout spec g1? new? build g2? deploy",
		"checkout g1? spec build g2? deploy",
		"checkout spec build g1? deploy",
		"checkout spec draft g1? build g2? deploy",
		"checkout spec build deploy",
		"checkout spec g1? build deploy",
		"checkout spec g2? build g1? deploy",
		"checkout spec g1b? build g2? deploy",
		"checkout spec g1? compile g2? deploy",
		"checkout spec g1 build g2? deploy",
		"checkout spec build g2? deploy",
		"checkout spec g1? g2? deploy",
		"setup checkout spec g1? build g2? deploy",
		"checkout spec start! g1? build g2? deploy",
		"checkout spec new? start! g1? build g2? deploy",
		"checkout spec g1? start! build g2? deploy",
	} {
		names := strings.Fields(steps)
		back := map[string]string{}
		work := workPartOf(names)
		for i, gate := range names {
			spec := stepAt(names, "spec")
			if strings.HasSuffix(gate, "?") && spec > 0 && spec < i && !strings.Contains(strings.Join(names[spec:i], " "), "!") {
				back[stepName(gate)] = "spec"
			}
		}
		for _, to := range []map[string]string{back, nil} {
			shape := gateShape{steps: steps, sendBack: to, retries: 2, work: work}
			pipelines = append(pipelines, loadedPipeline{steps: names, work: work, factory: shape.load(t)})
		}
	}
	for name, mode := range map[string]struct {
		changes bool
		orders  uint64
		least   map[string]int
	}{
		"the pipeline stays":   {false, 25, map[string]int{"starts from a step": 200, "runs with steps of a repository": 100}},
		"the pipeline changes": {true, 75, map[string]int{"starts from a step": 200, "runs with steps of a repository": 100, "files that no longer fit at a gate": 5, "stops when the run is made": 30, "stops at the claim": 30, "refused approvals": 30, "stops that name a step": 30}},
	} {
		t.Run(name, func(t *testing.T) {
			counts, orders := map[string]int{}, mode.orders
			if underRace && !mode.changes {
				orders /= 2
			}
			for order := range orders {
				r := rand.New(rand.NewPCG(order, 17))
				now := r.IntN(len(pipelines))
				e := gatesOn(t, databasetest.OpenSQLite(t), gated(bothGates))
				w := &walk{T: t, e: e, r: r, pipelines: pipelines, changes: mode.changes, hasFiles: order%2 == 1, work: map[string]savedWork{}, counts: counts}
				w.use(now)
				w.job = newJob(t, e, record.NewJob{})
				for range 30 {
					w.maybeChange(4)
					if !w.step(reloaded(t, e, w.job)) {
						break
					}
				}
				if t.Failed() {
					t.Fatalf("order %d", order)
				}
			}
			for what, least := range mode.least {
				if counts[what] < least {
					t.Errorf("%s = %d, want at least %d, so the orders miss them", what, counts[what], least)
				}
			}
			t.Logf("%v", counts)
		})
	}
}
