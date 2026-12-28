package engine_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	"github.com/LeonBerner/tsune/internal/database/databasetest"
	"github.com/LeonBerner/tsune/internal/engine"
	"github.com/LeonBerner/tsune/internal/factory/live"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/jobs"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
	"github.com/LeonBerner/tsune/internal/runs"
	"github.com/LeonBerner/tsune/internal/sources"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	planOfOne     = `[{"repo":"acme/storefront","prompt":"Show the currency."}]`
	afterAMerge   = `[{"repo":"acme/payments-api","prompt":"Return it.","on_merge":[{"repo":"acme/storefront","prompt":"Show it."}]}]`
	planOfAnother = `[{"repo":"acme/storefront","prompt":"Delete the prices."}]`

	theJobOfOne = `acme/storefront: Show the currency.
  runs change
  area=eu
  level=low
  > Show the currency.
`
	theDeploy = `acme/home: Add a currency
  runs deploy
  area=eu
  tag=latest
  target=staging
  > Add a currency
  > to each price.
`
)

func planSources() map[string]string {
	return map[string]string{
		"pipelines/plan.yaml": `description: Plan a change.
retry:
  run_failed: { retries: 1, backoff: 0s }
inputs:
  area: { description: Where, default: web }
  reference: { description: The reference, default: "" }
  internal: { description: Only for the plan, default: none }
steps:
  - { name: checkout, run: "true" }
  - { name: plan, run: "true" }
  - name: approve
    gate: { message: "Start these jobs?", send_back_to: plan }
  - { name: build, run: "true" }
  - name: start-work
    trigger: { from: jobs.json, pipelines: [change, careful], max: 4 }
  - name: start-deploy
    trigger: { pipeline: deploy, vars: { target: staging } }
  - name: approve-end
    gate: Is it done?
  - { name: end, run: "true" }
  - name: start-end
    trigger: { pipeline: deploy, vars: { target: end } }
`,
		"pipelines/change.yaml": `description: Change one project.
inputs:
  area: { description: Where, default: api }
  level: { description: How much, default: low }
steps:
  - { name: change, run: "true" }
`,
		"pipelines/careful.yaml": `description: Change one project with care.
inputs:
  reference: { description: The reference }
steps:
  - { name: change, run: "true" }
`,
		"pipelines/deploy.yaml": `description: Deploy.
inputs:
  target: { description: Where to }
  area: { description: Which part, default: all }
  tag: { description: Which build, default: latest }
steps:
  - { name: deploy, run: "true" }
`,
	}
}

func planWith(file, old, now string) map[string]string {
	files := planSources()
	if !strings.Contains(files[file], old) {
		panic(file + " has no " + old)
	}
	files[file] = strings.Replace(files[file], old, now, 1)
	return files
}

type gatePlan struct {
	*linkedSetup
	parent record.Job
}

func (p gatePlan) reload(t *testing.T, files map[string]string) {
	t.Helper()
	loaded := loadSources(t, files)
	settingsOf(p.eng).Change(func(s *live.Settings) { s.Factory = loaded })
}

func newGatePlan(t *testing.T, files map[string]string) gatePlan {
	t.Helper()
	p := gatePlan{linkedSetup: newLinkedSetup(t)}
	p.reload(t, files)
	parent, _, err := p.intake.Run(t.Context(), sources.RunRequest{
		Key: "plan", Pipeline: "plan", Origin: record.OriginAPI, Prompt: "Add a currency\nto each price.",
		Vars: map[string]string{"repo": "acme/home", "area": "eu", "reference": "PAY-7", "internal": "for the plan"},
	}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	p.parent = parent
	return p
}

func (p gatePlan) next(t *testing.T) *runnerv1.RunRequest {
	t.Helper()
	later(p.eng, 0)
	advance(t, p.eng, p.parent.ID)
	return assign(t, p.eng)
}

func keeps(step, file string) *runnerv1.Checkpoint {
	kept := &runnerv1.Checkpoint{FailedStep: step, HeadSHA: "1111111"}
	if file != "" {
		kept.ControlFiles = map[string]string{"jobs.json": file}
	}
	return kept
}

func (p gatePlan) waits(t *testing.T, run *runnerv1.RunRequest, file string) {
	t.Helper()
	complete(t, p.eng, run.RunID, runnerv1.Completion{State: string(runs.Waiting), GateStep: "approve", Checkpoint: keeps("approve", file)})
}

func atThePlanGate(t *testing.T, files map[string]string, file string) gatePlan {
	t.Helper()
	p := newGatePlan(t, files)
	p.waits(t, p.next(t), file)
	return p
}

func (p gatePlan) actions() engine.PersonActions {
	actions := personActions(p.eng)
	actions.Jobs, actions.Judge = p.store, p.eng
	return actions
}

func (p gatePlan) shows(t *testing.T) []engine.GateTrigger {
	t.Helper()
	shown, err := p.actions().GateTriggers(t.Context(), reloaded(t, p.eng, p.parent))
	if err != nil {
		t.Fatal(err)
	}
	return shown
}

func (p gatePlan) approves(t *testing.T) {
	t.Helper()
	if _, err := p.actions().Approve(t.Context(), p.parent.ID, "alice", "", engine.GateAnswer{}); err != nil {
		t.Fatal(err)
	}
}

func (p gatePlan) reports(t *testing.T, run *runnerv1.RunRequest, file string) {
	t.Helper()
	done := runnerv1.Completion{State: string(runs.Succeeded), Report: &runnerv1.Report{Outcome: runnerv1.OutcomeNoChange, Summary: "Done."}}
	for _, step := range run.Steps[max(0, stepOf(run, run.ResumeFromStep)):] {
		if step.Gate != nil {
			done.State, done.Report, done.GateStep, done.Checkpoint = string(runs.Waiting), nil, step.Name, keeps(step.Name, file)
			break
		}
		if step.Trigger == nil {
			continue
		}
		asked := runnerv1.TriggerRequest{Step: step.Name, Pipeline: step.Trigger.Pipeline, Vars: step.Trigger.Vars}
		if step.Trigger.From != "" {
			var err error
			if asked.Jobs, err = contract.ParseLinkedJobs([]byte(file), step.Trigger.Max); err != nil {
				t.Fatal(err)
			}
		}
		done.Triggers = append(done.Triggers, asked)
	}
	complete(t, p.eng, run.RunID, done)
}

type jobText struct{ repo, title, pipeline, request string }

func (j jobText) lines(vars map[string]string) string {
	request := strings.TrimSpace(j.request)
	if j.title == "" {
		j.title, _, _ = strings.Cut(request, "\n")
	}
	text := fmt.Sprintf("%s: %s\n  runs %s\n", j.repo, j.title, j.pipeline)
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		text += "  " + name + "=" + vars[name] + "\n"
	}
	return text + "  > " + strings.ReplaceAll(request, "\n", "\n  > ") + "\n"
}

func under(when, text string) string {
	return "  " + when + ":\n    " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n    ") + "\n"
}

func plannedText(planned []runnerv1.LinkedJob) string {
	var all []string
	for _, job := range planned {
		text := jobText{job.Repo, job.Title, job.Pipeline, job.Prompt}.lines(job.Vars)
		if len(job.OnPR) > 0 {
			text += under("on_pr", plannedText(job.OnPR))
		}
		if len(job.OnMerge) > 0 {
			text += under("on_merge", plannedText(job.OnMerge))
		}
		all = append(all, text)
	}
	slices.Sort(all)
	return strings.Join(all, "")
}

func shownText(shown []engine.GateTrigger) string {
	var all []runnerv1.LinkedJob
	for _, trigger := range shown {
		all = append(all, trigger.Jobs...)
	}
	return plannedText(all)
}

func (p gatePlan) startedText(t *testing.T) string {
	t.Helper()
	return p.textOf(t, p.children(t, p.parent.ID))
}

func (p gatePlan) textOf(t *testing.T, started []record.Job) string {
	t.Helper()
	var all []string
	for _, job := range started {
		text := jobText{job.Repo, job.Title, job.Agent, p.store.Request(t.Context(), job)}.lines(job.Vars)
		if len(job.Later.OnPR)+len(job.Later.OnMerge) > 0 {
			p.finish(t, job, runs.Succeeded, openPR())
			opened := p.children(t, job.ID)
			p.merge(t, job, "merged")
			merged := slices.DeleteFunc(p.children(t, job.ID), func(child record.Job) bool {
				return slices.ContainsFunc(opened, func(before record.Job) bool { return before.ID == child.ID })
			})
			if len(opened) > 0 {
				text += under("on_pr", p.textOf(t, opened))
			}
			if len(merged) > 0 {
				text += under("on_merge", p.textOf(t, merged))
			}
		}
		all = append(all, text)
	}
	slices.Sort(all)
	return strings.Join(all, "")
}

func (p gatePlan) startsNone(t *testing.T, step, reason string) {
	t.Helper()
	if started := p.startedText(t); started != "" {
		t.Fatalf("these jobs start:\n%s", started)
	}
	failed, history := reloaded(t, p.eng, p.parent), p.message(t, p.parent.ID)
	if failed.State != jobs.Failed || !strings.Contains(history, step) || !strings.Contains(history, reason) {
		t.Fatalf("the job is %s and says %q, want it failed at step %s with %q", failed.State, history, step, reason)
	}
}

func TestAGateShowsEachJobAsItStarts(t *testing.T) {
	long := strings.Repeat("a long value ", 77) + "\nwith an end"
	for name, test := range map[string]struct{ file, want string }{
		"no pipeline and no inputs": {planOfOne, theJobOfOne},
		"inputs of its own": {`[{"repo":"acme/storefront","title":"Show it","prompt":"Show the currency.","pipeline":"change","vars":{"area":"shop","level":"high"}}]`,
			"acme/storefront: Show it\n  runs change\n  area=shop\n  level=high\n  > Show the currency.\n"},
		"a required input of this job": {`[{"repo":"acme/payments-api","prompt":"Return it.","pipeline":"careful"}]`,
			"acme/payments-api: Return it.\n  runs careful\n  reference=PAY-7\n  > Return it.\n"},
		"an empty input": {`[{"repo":"acme/storefront","prompt":"Show it.","vars":{"area":""}}]`,
			"acme/storefront: Show it.\n  runs change\n  area=\n  level=low\n  > Show it.\n"},
		"a long input": {`[{"repo":"acme/storefront","prompt":"Show it.","vars":{"area":` + fmt.Sprintf("%q", long) + `}}]`,
			"acme/storefront: Show it.\n  runs change\n  area=" + long + "\n  level=low\n  > Show it.\n"},
		"the address of a repository": {`[{"repo":"https://github.com/ACME/storefront","prompt":"Show the currency."}]`, theJobOfOne},
		"no job in the file":          {`[]`, ""},
		"jobs that follow": {`[{"repo":"acme/payments-api","prompt":"Return it.","pipeline":"careful",
			"on_pr":[{"repo":"acme/storefront","prompt":"Show it.","vars":{"level":"high"}}],
			"on_merge":[{"repo":"acme/home","prompt":"Describe it.","on_merge":[{"repo":"acme/storefront","prompt":"Tell it.","pipeline":"careful"}]}]}]`,
			`acme/payments-api: Return it.
  runs careful
  reference=PAY-7
  > Return it.
  on_pr:
    acme/storefront: Show it.
      runs change
      area=eu
      level=high
      > Show it.
  on_merge:
    acme/home: Describe it.
      runs change
      area=eu
      level=low
      > Describe it.
      on_merge:
        acme/storefront: Tell it.
          runs careful
          reference=PAY-7
          > Tell it.
`},
	} {
		t.Run(name, func(t *testing.T) {
			p := atThePlanGate(t, planSources(), test.file)
			shown := p.shows(t)
			if len(shown) != 2 || shown[0].Step != "start-work" || shown[1].Step != "start-deploy" || shown[1].From != "" {
				t.Errorf("the gate shows %+v, want the two trigger steps before the next gate", shown)
			}
			p.approves(t)
			p.reports(t, p.next(t), test.file)
			want := theDeploy + test.want
			if started := p.startedText(t); started != want {
				t.Errorf("these jobs start:\n%s\nwant:\n%s", started, want)
			}
			if got := shownText(shown); got != want {
				t.Errorf("the gate shows:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestAGateSaysWhenItCannotShowTheJobsOfAFile(t *testing.T) {
	for name, test := range map[string]struct {
		file    string
		missing bool
	}{"no file yet": {"", true}, "a file that is no list": {"{", false}} {
		t.Run(name, func(t *testing.T) {
			shown := atThePlanGate(t, planSources(), test.file).shows(t)
			if len(shown) != 2 || shown[0].From != "jobs.json" || shown[0].Missing != test.missing || (shown[0].Invalid == "") != test.missing || len(shown[0].Jobs) != 0 {
				t.Errorf("the gate shows %+v, want start-work with no jobs, and start-deploy", shown)
			}
		})
	}
}

func TestAFixedTriggerThatCannotStartSaysSoAtTheGate(t *testing.T) {
	p := newGatePlan(t, planSources())
	files := planWith("pipelines/deploy.yaml", "Which build, default: latest", "Which build")
	files["pipelines/plan.yaml"] = strings.Replace(files["pipelines/plan.yaml"], "steps:", "  tag: { description: Which build, default: latest }\nsteps:", 1)
	p.reload(t, files)
	p.waits(t, p.next(t), planOfOne)
	shown := p.shows(t)
	if len(shown) != 2 || !strings.Contains(shown[1].Invalid, "tag") || len(shown[1].Jobs) != 0 {
		t.Fatalf("the gate shows %+v, want start-deploy refused for its input tag", shown)
	}
	p.approves(t)
	p.reload(t, planSources())
	p.reports(t, p.next(t), planOfOne)
	if started := p.startedText(t); started != theJobOfOne {
		t.Errorf("these jobs start:\n%s\nwant only:\n%s", started, theJobOfOne)
	}
	if got := reloaded(t, p.eng, p.parent); got.State == jobs.Failed {
		t.Errorf("the job failed: %s", p.message(t, p.parent.ID))
	}
}

func failedAtBuildWith(file string) runnerv1.Completion {
	return runnerv1.Completion{State: string(runs.Failed), FailedStep: "build", Checkpoint: keeps("build", file)}
}

func TestNoRunAfterAGateStartsJobsThatTheGateDidNotShow(t *testing.T) {
	const notAllowed = `[{"repo":"acme/storefront","prompt":"Show the currency.","pipeline":"deploy"}]`
	ways := map[string]func(t *testing.T, p gatePlan, file string) *runnerv1.RunRequest{
		"the first run": func(t *testing.T, p gatePlan, _ string) *runnerv1.RunRequest { return p.next(t) },
		"the run after a usage limit": func(t *testing.T, p gatePlan, file string) *runnerv1.RunRequest {
			limited := failedAtBuildWith(file)
			usageLimit(p.eng, time.Minute)(&limited)
			complete(t, p.eng, p.next(t).RunID, limited)
			later(p.eng, time.Hour)
			return p.next(t)
		},
		"a second rerun": func(t *testing.T, p gatePlan, file string) *runnerv1.RunRequest {
			for range 2 {
				for range 2 {
					complete(t, p.eng, p.next(t).RunID, failedAtBuildWith(file))
				}
				signal(t, p.eng, p.parent, orchestrator.Rerun{By: "alice", FromStep: "build"})
			}
			return p.next(t)
		},
	}
	for name, test := range map[string]struct{ atGate, now, want string }{
		"the same jobs":              {planOfOne, planOfOne, theDeploy + theJobOfOne},
		"other jobs":                 {planOfOne, planOfAnother, ""},
		"an empty list":              {`[]`, planOfOne, ""},
		"a file that was refused":    {notAllowed, planOfOne, ""},
		"a file that was not a list": {`{`, planOfOne, ""},
	} {
		for way, run := range ways {
			t.Run(name+" in "+way, func(t *testing.T) {
				p := atThePlanGate(t, planSources(), test.atGate)
				p.approves(t)
				resumed := run(t, p, test.now)
				if resumed == nil || resumed.ResumeFromStep != "build" {
					t.Fatalf("run = %+v, want it to start at build", resumed)
				}
				p.reports(t, resumed, test.now)
				if test.want == "" {
					p.startsNone(t, "start-work", "jobs.json")
				} else if started := p.startedText(t); started != test.want {
					t.Errorf("these jobs start:\n%s\nwant:\n%s", started, test.want)
				}
			})
		}
	}
}

func TestAChangedPipelineChangesNoJobThatTheGateShowed(t *testing.T) {
	changes := map[string]map[string]string{
		"an input of a trigger step": planWith("pipelines/plan.yaml", "target: staging", "target: production"),
		"the first pipeline":         planWith("pipelines/plan.yaml", "[change, careful]", "[careful, change]"),
		"a default":                  planWith("pipelines/change.yaml", "default: low", "default: high"),
	}
	for moment, goOn := range map[string]func(t *testing.T, p gatePlan, change func()){
		"before the approval": func(t *testing.T, p gatePlan, change func()) {
			change()
			if again := shownText(p.shows(t)); again != theDeploy+theJobOfOne {
				t.Errorf("after the change, the gate shows:\n%s", again)
			}
			p.approves(t)
		},
		"after the approval": func(t *testing.T, p gatePlan, change func()) {
			p.approves(t)
			change()
		},
		"before a retry": func(t *testing.T, p gatePlan, change func()) {
			p.approves(t)
			complete(t, p.eng, p.next(t).RunID, failedAtBuildWith(planOfOne))
			change()
		},
	} {
		for name, files := range changes {
			t.Run(name+" "+moment, func(t *testing.T) {
				p := atThePlanGate(t, planSources(), planOfOne)
				shown := shownText(p.shows(t))
				goOn(t, p, func() { p.reload(t, files) })
				p.reports(t, p.next(t), planOfOne)
				if started := p.startedText(t); started != shown {
					t.Errorf("these jobs start:\n%s\nbut the gate showed:\n%s", started, shown)
				}
			})
		}
	}
}

func (p gatePlan) notDelivered(t *testing.T, id string) string {
	t.Helper()
	rows, err := p.store.Deliveries(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err = engine.HideTriggerErrors(t.Context(), rows, func(context.Context, []string) (jobs.Repos, error) { return jobs.EveryRepo(), nil }); err != nil {
		t.Fatal(err)
	}
	var reasons []string
	for _, row := range rows {
		if row.Kind == record.DeliverTrigger && row.DeliveredAt != nil && row.LastError != "" {
			reasons = append(reasons, row.LastError)
		}
	}
	return strings.Join(reasons, "\n")
}

const stepAfterTheTriggers = "  - name: approve-end"

func withTheTrigger(trigger string) map[string]string {
	return planWith("pipelines/plan.yaml", stepAfterTheTriggers, "  - name: start-more\n    trigger: "+trigger+"\n"+stepAfterTheTriggers)
}

func TestAFixedTriggerThatIsNotAsTheGateShowedSaysWhyItStartsNoJob(t *testing.T) {
	for name, test := range map[string]struct {
		files        map[string]string
		want, reason string
	}{
		"the step is new": {withTheTrigger("{ pipeline: deploy, vars: { target: more } }"), theDeploy + theJobOfOne, "gate approve"},
		"an input is new": {planWith("pipelines/deploy.yaml", "steps:", "  mode: { description: How, default: fast }\nsteps:"), theJobOfOne, "mode"},
	} {
		t.Run(name, func(t *testing.T) {
			p := atThePlanGate(t, planSources(), planOfOne)
			p.approves(t)
			p.reload(t, test.files)
			p.reports(t, p.next(t), planOfOne)
			if started := p.startedText(t); started != test.want {
				t.Errorf("these jobs start:\n%s\nwant:\n%s", started, test.want)
			}
			if got := reloaded(t, p.eng, p.parent); got.State != jobs.Waiting {
				t.Errorf("the job is %s, want it at the next gate", got.State)
			}
			if reasons := p.notDelivered(t, p.parent.ID); !strings.Contains(reasons, test.reason) {
				t.Errorf("the page says %q, want a reason with %q", reasons, test.reason)
			}
		})
	}
}

func TestATriggerStepWithAFileThatIsNewSinceTheGateStartsNoJob(t *testing.T) {
	p := atThePlanGate(t, planSources(), planOfOne)
	p.approves(t)
	p.reload(t, withTheTrigger("{ from: jobs.json, pipelines: [change], max: 4 }"))
	p.reports(t, p.next(t), planOfOne)
	p.startsNone(t, "start-more", "approve")
}

func TestAGateWithNoKeptPlanStartsNoJob(t *testing.T) {
	p := atThePlanGate(t, planSources(), planOfOne)
	p.approves(t)
	if _, err := databasetest.SQL(p.db).ExecContext(t.Context(), `UPDATE runs SET gate_plan=''`); err != nil {
		t.Fatal(err)
	}
	p.reports(t, p.next(t), planOfOne)
	p.startsNone(t, "start-work", "approve")
}

func TestTheLastGateBeforeAStepShowsItsJob(t *testing.T) {
	p := atThePlanGate(t, planSources(), planOfOne)
	p.approves(t)
	p.reports(t, p.next(t), planOfOne)
	last := strings.Replace(theDeploy, "staging", "end", 1)
	if shown := shownText(p.shows(t)); shown != last {
		t.Fatalf("the last gate shows:\n%s\nwant:\n%s", shown, last)
	}
	p.approves(t)
	p.reports(t, p.next(t), planOfOne)
	if started, want := p.startedText(t), last+theDeploy+theJobOfOne; started != want {
		t.Errorf("these jobs start:\n%s\nwant:\n%s", started, want)
	}
}

func TestAJobWithNoGateBeforeItGetsTheInputsOfTheDayWhenItStarts(t *testing.T) {
	const first = "acme/payments-api: Return it.\n  runs change\n  area=eu\n  level=low\n  > Return it.\n"
	for name, test := range map[string]struct{ old, now, inputs string }{
		"an optional input is gone": {"  level: { description: How much, default: low }\n", "", "  area=eu\n"},
		"an optional input is new":  {"steps:", "  mode: { description: How, default: fast }\nsteps:", "  area=eu\n  level=low\n  mode=fast\n"},
	} {
		t.Run(name, func(t *testing.T) {
			noGate := planWith("pipelines/plan.yaml", "  - name: approve\n    gate: { message: \"Start these jobs?\", send_back_to: plan }\n", "")
			p := newGatePlan(t, noGate)
			p.reports(t, p.next(t), afterAMerge)
			p.children(t, p.parent.ID)
			changed := planWith("pipelines/change.yaml", test.old, test.now)
			changed["pipelines/plan.yaml"] = noGate["pipelines/plan.yaml"]
			p.reload(t, changed)
			want := theDeploy + first + under("on_merge", "acme/storefront: Show it.\n  runs change\n"+test.inputs+"  > Show it.\n")
			if started := p.startedText(t); started != want {
				t.Errorf("these jobs start:\n%s\nwant:\n%s", started, want)
			}
		})
	}
}

func TestAPlanThatCannotStartAnyMoreStartsNone(t *testing.T) {
	const two = `[{"repo":"acme/payments-api","prompt":"Return it.","pipeline":"careful"},{"repo":"acme/storefront","prompt":"Show it."}]`
	noChange := planWith("pipelines/plan.yaml", "[change, careful]", "[careful]")
	delete(noChange, "pipelines/change.yaml")
	for name, test := range map[string]struct {
		change func(t *testing.T, p gatePlan)
		reason string
		during bool
	}{
		"the repository is no project": {func(_ *testing.T, p gatePlan) { setHome(p.eng, "", "acme/storefront") }, "acme/storefront", false},
		"the pipeline is gone":         {func(t *testing.T, p gatePlan) { p.reload(t, noChange) }, "change", false},
		"an input is gone": {func(t *testing.T, p gatePlan) {
			p.reload(t, planWith("pipelines/change.yaml", "  level: { description: How much, default: low }\n", ""))
		}, "level", false},
		"an optional input is new": {func(t *testing.T, p gatePlan) {
			p.reload(t, planWith("pipelines/change.yaml", "steps:", "  mode: { description: How, default: fast }\nsteps:"))
		}, "mode", false},
		"an optional input is new while the run works": {func(t *testing.T, p gatePlan) {
			p.reload(t, planWith("pipelines/change.yaml", "steps:", "  mode: { description: How, default: fast }\nsteps:"))
		}, "mode", true},
		"an input is required now": {func(t *testing.T, p gatePlan) {
			p.reload(t, planWith("pipelines/change.yaml", "steps:", "  owner: { description: Who }\nsteps:"))
		}, "owner", false},
	} {
		t.Run(name, func(t *testing.T) {
			p := atThePlanGate(t, planSources(), two)
			p.approves(t)
			if !test.during {
				test.change(t, p)
			}
			run := p.next(t)
			if test.during {
				test.change(t, p)
			}
			p.reports(t, run, two)
			p.startsNone(t, "start-work", test.reason)
		})
	}
}

func TestAGateThatAsksAgainShowsAndStartsTheNewPlan(t *testing.T) {
	p := atThePlanGate(t, planSources(), planOfOne)
	if _, err := p.actions().SendBack(t.Context(), p.parent.ID, "alice", "", engine.SendBack{Message: "Another plan."}); err != nil {
		t.Fatal(err)
	}
	p.waits(t, p.next(t), planOfAnother)
	want := theDeploy + strings.ReplaceAll(theJobOfOne, "Show the currency.", "Delete the prices.")
	if shown := shownText(p.shows(t)); shown != want {
		t.Errorf("the gate shows:\n%s\nwant:\n%s", shown, want)
	}
	p.approves(t)
	p.reports(t, p.next(t), planOfAnother)
	if started := p.startedText(t); started != want {
		t.Errorf("these jobs start:\n%s\nwant:\n%s", started, want)
	}
}

func TestAJobThatStartsLaterHasTheInputsThatTheGateShowed(t *testing.T) {
	p := atThePlanGate(t, planSources(), afterAMerge)
	shown := shownText(p.shows(t))
	p.approves(t)
	p.reports(t, p.next(t), afterAMerge)
	p.reload(t, planWith("pipelines/change.yaml", "default: low }", "default: high }"))
	if started := p.startedText(t); started != shown {
		t.Errorf("these jobs start:\n%s\nbut the gate showed:\n%s", started, shown)
	}
}

func TestAJobThatStartsWithAnOpenPullRequestHasTheInputsThatTheGateShowed(t *testing.T) {
	file := strings.Replace(afterAMerge, "on_merge", "on_pr", 1)
	p := atThePlanGate(t, planSources(), file)
	shown := shownText(p.shows(t))
	p.approves(t)
	p.reports(t, p.next(t), file)
	p.reload(t, planWith("pipelines/change.yaml", "default: low }", "default: high }"))
	if started := p.startedText(t); started != shown || !strings.Contains(shown, "on_pr") {
		t.Errorf("these jobs start:\n%s\nbut the gate showed:\n%s", started, shown)
	}
}

func TestANewInputStopsAJobThatStartsLater(t *testing.T) {
	p := atThePlanGate(t, planSources(), afterAMerge)
	p.approves(t)
	p.reports(t, p.next(t), afterAMerge)
	started := p.children(t, p.parent.ID)
	at := slices.IndexFunc(started, func(job record.Job) bool { return job.Repo == "acme/payments-api" })
	if at < 0 {
		t.Fatalf("these jobs start:\n%+v\nwant the first one of the plan", started)
	}
	p.reload(t, planWith("pipelines/change.yaml", "steps:", "  mode: { description: How, default: fast }\nsteps:"))
	p.finish(t, started[at], runs.Succeeded, openPR())
	p.merge(t, started[at], "merged")
	if late := p.children(t, started[at].ID); len(late) != 0 {
		t.Errorf("these jobs start after the merge:\n%s", p.textOf(t, late))
	}
	if reasons := p.notDelivered(t, started[at].ID); !strings.Contains(reasons, "mode") {
		t.Errorf("the page says %q, want a reason with the new input", reasons)
	}
}

func TestAGateShowsWhatItCanOfAMergeGateRun(t *testing.T) {
	files := planSources()
	files["pipelines/plan.yaml"] = strings.NewReplacer("inputs:", "merge_gate_run: judge\ninputs:", "  - name: start-work", "  - { name: judge, run: \"true\" }\n  - name: start-work").Replace(files["pipelines/plan.yaml"])
	files["pipelines/plan.yaml"], _, _ = strings.Cut(files["pipelines/plan.yaml"], "  - name: approve-end")
	p := newGatePlan(t, files)
	p.waits(t, p.next(t), planOfOne)
	shown := p.shows(t)
	if len(shown) != 2 || !shown[0].Missing || shownText(shown) != theDeploy {
		t.Errorf("the gate shows %+v, want that it cannot show the jobs of start-work, and the job of start-deploy", shown)
	}
	p.approves(t)
	p.forge.SetPR("acme/home", p.parent.Branch(), openPR())
	p.forge.SetPull("acme/home", &forgetest.Pull{PR: forge.PullRequest{Number: 7, State: forge.PROpen, HeadSHA: homeCommit}})
	run := p.next(t)
	branchAt(p.eng, p.parent, homeCommit)
	complete(t, p.eng, run.RunID, runnerv1.Completion{State: string(runs.Succeeded), Report: &runnerv1.Report{Outcome: runnerv1.OutcomePRReady, Summary: "Opened."}, Change: changeEndedAt(t, homeCommit)})
	files["pipelines/plan.yaml"] = strings.Replace(files["pipelines/plan.yaml"], "target: staging", "target: production", 1)
	p.reload(t, files)
	judge := p.next(t)
	if judge == nil || judge.HeadSHA != homeCommit {
		t.Fatalf("run = %+v, want the merge gate run", judge)
	}
	p.reports(t, judge, planOfOne)
	if started, want := p.startedText(t), theDeploy+theJobOfOne; started != want {
		t.Errorf("these jobs start:\n%s\nwant:\n%s", started, want)
	}
}

func TestAPauseThatFailsLeavesNoPlanThatStartsLater(t *testing.T) {
	files := planWith("pipelines/plan.yaml", "gate: Is it done?", "gate: { message: Done, timeout: 72h }")
	noTimeout := maps.Clone(files)
	files["pipelines/plan.yaml"] = strings.Replace(files["pipelines/plan.yaml"], "send_back_to: plan", "send_back_to: plan, timeout: 72h", 1)
	noTimeout["pipelines/plan.yaml"] = strings.Replace(noTimeout["pipelines/plan.yaml"], "target: staging", "target: production", 1)
	p := gatePlan{linkedSetup: newLinkedSetup(t)}
	p.reload(t, files)
	var err error
	if p.parent, _, err = p.eng.Start(t.Context(), record.NewJob{
		Source: "schedule:nightly", SourceKey: "schedule:nightly:1", Origin: record.OriginSchedule, Repo: "acme/home", Agent: "plan",
		Title: "Add a currency", Body: "Add a currency", Vars: map[string]string{"area": "eu", "reference": "PAY-7"},
	}); err != nil {
		t.Fatal(err)
	}
	p.waits(t, p.next(t), planOfOne)
	shown := shownText(p.shows(t))
	p.approves(t)
	for range 2 {
		complete(t, p.eng, p.next(t).RunID, failedAtBuildWith(planOfOne))
	}
	p.reload(t, noTimeout)
	signal(t, p.eng, p.parent, orchestrator.Rerun{By: "alice", FromStep: "plan"})
	p.waits(t, p.next(t), planOfOne)
	if failed := reloaded(t, p.eng, p.parent); failed.State != jobs.Failed {
		t.Fatalf("the job is %s, want it failed at a gate with no timeout", failed.State)
	}
	signal(t, p.eng, p.parent, orchestrator.Rerun{By: "alice", FromStep: "build"})
	p.reports(t, p.next(t), planOfOne)
	if started := p.startedText(t); started != shown {
		t.Errorf("these jobs start:\n%s\nbut the gate showed:\n%s", started, shown)
	}
}
