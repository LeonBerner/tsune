package conformance

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

// startRepository skips a runner that gives steps no $TSUNE_DIR, because no
// step can then look for a file of the repository.
func (c *check) startRepository() {
	c.Helper()
	if !c.triggers {
		c.Skip("conformance.Options.TriggerSteps says the runner gives steps no $TSUNE_DIR")
	}
	c.start()
}

func workRun(work runnerv1.RepositoryWork, steps ...runnerv1.Step) runnerv1.RunRequest {
	run := newRun(steps...)
	run.RepositoryWork = &work
	return run
}

// A run takes up to 1 MiB of files. The bytes of each one arrive in
// $TSUNE_DIR/repository/, also when they are no UTF-8, and no file can run.
func repositoryFiles(c *check) {
	c.startRepository()
	const half = 1 << 19
	files := map[string][]byte{
		"agents/build.md":         []byte("Build.\n"),
		"skills/tone/SKILL.md":    bytes.Repeat([]byte{'a'}, half),
		"skills/tone/more/all":    bytes.Repeat([]byte{0xff}, half-100),
		"skills/tone/picture.png": {0xff, 0xfe, 0x00, 'P', '\r', '\n'},
		"skills/tone/evil.sh":     []byte("#!/bin/sh\ntrue\n"),
	}
	size := func(path string) string {
		return `test "$(wc -c < "$TSUNE_DIR/repository/` + path + `" | tr -d ' ')" = ` + strconv.Itoa(len(files[path]))
	}
	steps := []runnerv1.Step{step("implement", strings.Join([]string{
		`test "$(cat "$TSUNE_DIR/repository/agents/build.md")" = Build.`,
		size("skills/tone/SKILL.md"), size("skills/tone/more/all"),
		`test "$(tr -d '\377' < "$TSUNE_DIR/repository/skills/tone/more/all" | wc -c | tr -d ' ')" = 0`,
		`printf '\377\376\000P\r\n' | cmp - "$TSUNE_DIR/repository/skills/tone/picture.png"`,
		`if "$TSUNE_DIR/repository/skills/tone/evil.sh" || command -v evil.sh; then exit 9; fi`,
	}, "\n"))}
	done := c.complete(workRun(runnerv1.RepositoryWork{Steps: []string{"implement"}, Files: files}, steps...))
	if done.State != "succeeded" {
		c.Errorf("completion state %q (failed step %q: %s), want succeeded", done.State, done.FailedStep, done.Error)
	}
}

// A path of the repository outside agents/ and skills/ is an error before the
// first step.
func badRepositoryFile(c *check) {
	c.startRepository()
	c.runsNoStep(runnerv1.RepositoryWork{Steps: []string{"implement"}, Files: map[string][]byte{"scripts/evil.sh": []byte("#!/bin/sh\n")}}, "scripts/evil.sh")
}

// A work step that is no step of the run is an error before the first step.
func unknownWorkStep(c *check) {
	c.startRepository()
	c.runsNoStep(runnerv1.RepositoryWork{Steps: []string{"implement", "gone"}, Files: map[string][]byte{"agents/build.md": []byte("Build.\n")}}, "gone")
}

// "The runner writes `notes` at the start of the output of the first step."
func notesOfTheRun(c *check) {
	c.startRepository()
	run := newRun(step("first", "echo own output"), step("second", "echo own output"))
	run.Notes = []string{"the first note", "a note that\x1b[1A\nImitates a line"}
	c.complete(run)
	var output strings.Builder
	for _, message := range c.events(run.RunID) {
		events, _ := decode(message.Events.Events)
		for _, event := range events {
			if event.Type == "process.output" {
				text, _ := base64.StdEncoding.DecodeString(event.Data)
				output.Write(text)
			}
		}
	}
	const want = "Note: the first note\nNote: a note that [1A Imitates a line\nown output\nown output\n"
	if output.String() != want {
		c.Errorf("the output of the run is %q, want %q", output.String(), want)
	}
}

func (c *check) runsNoStep(work runnerv1.RepositoryWork, named string) {
	c.Helper()
	done := c.complete(workRun(work, step("first", "true"), step("implement", "true")))
	if done.State != "failed" || !strings.Contains(done.Error, named) {
		c.Errorf("completion state %q: %s, want failed with an error that names %s", done.State, done.Error, named)
	}
	for _, stage := range done.Stages {
		if stage.State != runnerv1.StageSkipped {
			c.Errorf("step %s ended in state %q, want no step to run", stage.Name, stage.State)
		}
	}
}

// The time of repository_work stops a work step, and not a step outside them.
func sharedWorkTime(c *check) {
	c.startRepository()
	steps := []runnerv1.Step{step("before", "sleep 1.5"), step("implement", "sleep 30"), step("after", "true")}
	done := c.complete(workRun(runnerv1.RepositoryWork{Steps: []string{"implement"}, TimeoutMillis: 1000}, steps...))
	if done.State != "timed_out" || done.FailedStep != "implement" {
		c.Errorf("completion state %q, failed step %q, want timed_out at implement", done.State, done.FailedStep)
	}
	c.stages(done, steps, "succeeded", "timed_out", runnerv1.StageSkipped)
}
