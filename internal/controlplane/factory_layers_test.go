package controlplane_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/factory"
)

const (
	builtInRules  = "prompts/rules.md"
	builtInScript = "scripts/checkout.sh"
)

func builtIn(t *testing.T, path string) string {
	t.Helper()
	body, err := fs.ReadFile(factory.Shipped(), path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func startBesideTheSettings(t *testing.T) *reloadable {
	t.Helper()
	files := factoryFiles{root: t.TempDir()}
	files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n"))
	return &reloadable{Plane: files.start(t, planetest.Options{}), files: files}
}

func (r *reloadable) unchanged(t *testing.T, when string) {
	t.Helper()
	if changes := r.onDisk(t); !proto.Equal(changes, &tsunev1.GetFactoryChangesResponse{}) {
		t.Errorf("%s, the changes are %v, want none", when, changes)
	}
	if _, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true}); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "has not changed") {
		t.Errorf("%s, an eval of the files on disk = %v, want it to say that nothing changed", when, err)
	}
	if reloaded := r.reload(t); len(reloaded.Changed) != 0 {
		t.Errorf("%s, a reload = %v, want no change", when, reloaded)
	}
}

func (r *reloadable) onlyChange(t *testing.T, path string, kind tsunev1.FactoryFileChangeKind) *tsunev1.GetFactoryChangesResponse {
	t.Helper()
	changes := r.onDisk(t)
	if len(changes.Files) != 1 || changes.Files[0].Path != path || changes.Files[0].Kind != kind || changes.Problem != "" || changes.Candidate == "" {
		t.Fatalf("changes = %v, want %s of %s alone", changes, kind, path)
	}
	return changes
}

func TestABuiltInFileThatIsNotInTheFolderIsNoChange(t *testing.T) {
	r := startBesideTheSettings(t)
	r.unchanged(t, "with only the settings")
	r.files.write(t, builtInRules, builtIn(t, builtInRules))
	r.unchanged(t, "with a copy of a built-in file")
	r.files.remove(t, builtInRules)
	r.unchanged(t, "with the copy removed")
}

func TestAFileThatReplacesABuiltInOneIsAChangeOfIt(t *testing.T) {
	const changed = tsunev1.FactoryFileChangeKind_FACTORY_FILE_CHANGE_KIND_CHANGED
	r := startBesideTheSettings(t)
	firstLine, _, _ := strings.Cut(builtIn(t, builtInRules), "\n")

	r.files.write(t, builtInRules, "Our rules.\n")
	changes := r.onlyChange(t, builtInRules, changed)
	if diff := changes.Files[0].Diff; !strings.Contains(diff, "\n-"+firstLine+"\n") || !strings.Contains(diff, "\n+Our rules.\n") {
		t.Errorf("diff = %s, want one from the built-in file to the new one", diff)
	}
	if !slices.Contains(changes.Pipelines, "default") {
		t.Errorf("the change touches %v, want the built-in default pipeline too", changes.Pipelines)
	}
	r.Log.Forget()
	if reloaded := r.reload(t); !slices.Equal(reloaded.Changed, []string{"prompt updated: rules.md"}) {
		t.Errorf("reload = %v, want the prompt updated", reloaded)
	}
	if want := "tsune: 1 file from " + r.files.path("") + ": replaces " + builtInRules + "\n"; strings.Count(r.Log.String(), want) != 1 {
		t.Errorf("the log = %q, want the line %q", r.Log, want)
	}
	r.unchanged(t, "after the reload")

	r.files.remove(t, builtInRules)
	changes = r.onlyChange(t, builtInRules, changed)
	if diff := changes.Files[0].Diff; !strings.Contains(diff, "\n-Our rules.\n") || !strings.Contains(diff, "\n+"+firstLine+"\n") {
		t.Errorf("diff = %s, want one back to the built-in file", diff)
	}
	if reloaded := r.reload(t); !slices.Equal(reloaded.Changed, []string{"prompt updated: rules.md"}) {
		t.Errorf("reload = %v, want the built-in prompt back", reloaded.Changed)
	}
}

func TestAFileOfThePersonAloneIsAddedAndRemoved(t *testing.T) {
	r := startBesideTheSettings(t)
	r.files.write(t, "pipelines/ours.yaml", "description: Ours.\nextends: default\n")
	changes := r.onlyChange(t, "pipelines/ours.yaml", tsunev1.FactoryFileChangeKind_FACTORY_FILE_CHANGE_KIND_ADDED)
	if !slices.Equal(changes.Pipelines, []string{"ours"}) {
		t.Errorf("the change touches %v, want the new pipeline alone", changes.Pipelines)
	}
	r.changes(t, "pipeline added: ours")
	if ours := r.pipeline(t, "ours"); ours == nil || len(ours.Steps) != len(r.pipeline(t, "default").Steps) {
		t.Errorf("ours = %v, want the steps of the built-in default", ours)
	}
	r.files.remove(t, "pipelines/ours.yaml")
	r.onlyChange(t, "pipelines/ours.yaml", tsunev1.FactoryFileChangeKind_FACTORY_FILE_CHANGE_KIND_REMOVED)
	r.changes(t, "pipeline removed: ours")
}

func TestAFolderThatCannotBeReadKeepsTheFactoryThatRuns(t *testing.T) {
	r := startBesideTheSettings(t)
	r.files.write(t, "agents/implement.md", "---\nharness: codex\n---\nOur way.\n")
	r.changes(t, "agent updated: implement")
	if err := os.RemoveAll(r.files.path("agents")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), r.files.path("agents")); err != nil {
		t.Fatal(err)
	}

	if changes := r.onDisk(t); !strings.Contains(changes.Problem, "agents") || strings.Contains(changes.Problem, r.files.root) || len(changes.Files) != 0 || changes.Candidate != "" {
		t.Errorf("changes = %v, want only the problem with agents", changes)
	}
	if _, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true}); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("an eval of the files on disk = %v, want it to say that they cannot be read", err)
	}
	r.refuses(t, "agents")
	agents := planetest.Must(t, r.Operator.Agents.ListAgents, &tsunev1.ListAgentsRequest{}).Agents
	if !slices.ContainsFunc(agents, func(agent *tsunev1.Agent) bool {
		return agent.Name == "implement" && agent.Options.GetHarness() == "codex"
	}) {
		t.Errorf("agents = %v, want the person's implement agent to stay", agents)
	}
}

func TestAFolderThatTheConfigNamesMustStayThere(t *testing.T) {
	for _, name := range []string{"ours", "factory"} {
		t.Run(name, func(t *testing.T) {
			files := factoryFiles{t.TempDir(), name}
			files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n  factory: "+name+"\n"))
			files.write(t, builtInRules, "Our rules.\n")
			r := &reloadable{Plane: files.start(t, planetest.Options{}), files: files}
			r.unchanged(t, "with the folder in place")

			if err := os.Rename(filepath.Join(files.root, name), filepath.Join(files.root, "moved")); err != nil {
				t.Fatal(err)
			}
			want := name + " does not exist"
			if changes := r.onDisk(t); !strings.Contains(changes.Problem, want) || strings.Contains(changes.Problem, files.root) || changes.Candidate != "" || len(changes.Files) != 0 {
				t.Errorf("changes = %v, want only the problem with the folder", changes)
			}
			r.refuses(t, want)
			r.refuses(t, "remove server.factory")
			if _, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true}); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), want) {
				t.Errorf("an eval of the files on disk = %v, want it to name the folder", err)
			}
		})
	}
}

func TestAMisnamedFileOfAFolderThatTheConfigNamesChangesNothingAndIsNamed(t *testing.T) {
	for name, test := range map[string]struct {
		path  string
		names []string
	}{
		"a pipeline with another extension": {"pipelines/default.yml", []string{"pipelines/default.yml"}},
		"a folder with another name":        {"prompt/rules.md", []string{"prompt"}},
		"a prompt in another case":          {"prompts/Rules.md", []string{"prompts/Rules.md", builtInRules}},
	} {
		t.Run(name, func(t *testing.T) {
			files := factoryFiles{t.TempDir(), "ours"}
			files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n  factory: ours\n"))
			files.write(t, "README.md", "# Ours\n")
			r := &reloadable{Plane: files.start(t, planetest.Options{}), files: files}
			r.files.write(t, test.path, "Our rules.\n")
			changes := r.onDisk(t)
			_, evalErr := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true})
			if evalErr == nil || changes.Candidate != "" || strings.Contains(changes.Problem, r.files.root) {
				t.Fatalf("changes = %v, and an eval of the files on disk = %v, want both to refuse the folder", changes, evalErr)
			}
			for _, want := range test.names {
				if !strings.Contains(changes.Problem, want) || !strings.Contains(evalErr.Error(), want) {
					t.Errorf("the problem is %q and an eval says %v, want %s in both", changes.Problem, evalErr, want)
				}
				r.refuses(t, want)
			}
		})
	}
}

func TestANameBesideTheSettingsThatNothingReadsIsOnlyAWarningOfAReload(t *testing.T) {
	r := startBesideTheSettings(t)
	r.files.write(t, "notes/todo.md", "x")
	r.files.write(t, "old.md", "x")
	r.unchanged(t, "with names that nothing reads")
	if warnings := r.reload(t).Warnings; len(warnings) != 1 || !strings.Contains(warnings[0], "notes") || !strings.Contains(warnings[0], "old.md") {
		t.Errorf("warnings = %q, want one with both names", warnings)
	}
	r.files.write(t, "pipelines/default.yml", "Our rules.\n")
	r.refuses(t, "pipelines/default.yml")
}

func TestAnOldFactoryFolderStopsAReloadUntilTheSettingsNameIt(t *testing.T) {
	r := startBesideTheSettings(t)
	put(t, filepath.Join(r.files.root, "factory", "prompts", "merge-policy.md"), "Each change needs a person.\n")
	if changes := r.onDisk(t); !strings.Contains(changes.Problem, "server.factory") || strings.Contains(changes.Problem, r.files.root) || changes.Candidate != "" || len(changes.Files) != 0 {
		t.Errorf("changes = %v, want only the problem with the old folder", changes)
	}
	if _, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true}); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "server.factory") {
		t.Errorf("an eval of the files on disk = %v, want it to name the old folder", err)
	}
	r.refuses(t, "server.factory: factory")
	r.configure(t, "server:\n  listen: 127.0.0.1:0\n  factory: factory\n")
	r.changes(t, "prompt updated: merge-policy.md")
}

func TestAPageNamesASecretInTheFactoryOnlyByItsSettingAndItsFolder(t *testing.T) {
	for name, folder := range map[string]string{"beside the settings": "", "a folder that they name": "factory"} {
		t.Run(name, func(t *testing.T) {
			files, outside := factoryFiles{root: t.TempDir(), folder: folder}, t.TempDir()
			server := "server:\n  listen: 127.0.0.1:0\n  database: " + filepath.Join(outside, "secrets", "jobs.db") + "\n"
			if folder != "" {
				server += "  factory: " + folder + "\n"
				put(t, files.path("README.md"), "")
			}
			files.configure(t, withSections(server))
			r := &reloadable{Plane: files.start(t, planetest.Options{}), files: files}
			if err := os.Symlink(filepath.Join(outside, "secrets"), files.path("prompts")); err != nil {
				t.Fatal(err)
			}
			_, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true})
			if planetest.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Fatalf("an eval of the files on disk = %v", err)
			}
			for page, problem := range map[string]string{"the factory page": r.onDisk(t).Problem, "an eval": err.Error()} {
				if want := "server.database is in prompts/"; !strings.Contains(problem, want) {
					t.Errorf("%s says %q, want %q", page, problem, want)
				}
				for _, secret := range []string{files.root, outside, filepath.Base(files.root), "secrets", "jobs.db"} {
					if strings.Contains(problem, secret) {
						t.Errorf("%s says %q, which shows %s", page, problem, secret)
					}
				}
			}
		})
	}
}

func (r *reloadable) keepsOut(t *testing.T, want, secret string) {
	t.Helper()
	changes := r.onDisk(t)
	if !strings.Contains(changes.Problem, want) || len(changes.Files) != 0 || changes.Candidate != "" || strings.Contains(changes.String(), secret) || strings.Contains(changes.String(), r.files.root) {
		t.Errorf("the factory page gives %v, want only a problem with %q", changes, want)
	}
	if _, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true}); planetest.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), r.files.root) {
		t.Errorf("an eval of the files on disk = %v, want a refusal that says %q", err, want)
	}
}

func TestASecretThatTheWrittenSettingsNameStaysOutOfTheFactory(t *testing.T) {
	const listen = "server:\n  listen: 127.0.0.1:0\n"
	app := func(key string) string {
		return "github:\n  handle: tsune-bot\n  repositories: [owner/alpha]\n  app: {id: 7, " + key + "}\n"
	}
	for name, test := range map[string]struct {
		setting string
		written func(secret string) string
	}{
		"the key of the app":     {"github.app", func(string) string { return app("private_key_file: scripts/secret") }},
		"the command of the app": {"github.app", func(secret string) string { return app("private_key_command: [cat, " + secret + "]") }},
		"the key of the server":  {"server.tls_key", func(string) string { return listen + "  tls_cert: tls.crt\n  tls_key: scripts/secret\n" }},
		"the database":           {"server.database", func(secret string) string { return listen + "  database: " + secret + "\n" }},
		"the key of a PostgreSQL role": {"server.database", func(secret string) string {
			return listen + "  database: postgres://me@db.example.test/tsune?sslkey=" + secret + "\n"
		}},
	} {
		for runner, options := range map[string]planetest.Options{"own runner": {BuiltIn: planetest.BuiltIn{Name: builtInName, Token: builtInToken}}, "no runner": {}} {
			t.Run(name+"/"+runner, func(t *testing.T) {
				files := factoryFiles{root: t.TempDir()}
				files.configure(t, withSections(listen))
				r := &reloadable{Plane: files.start(t, options), files: files}
				secret := files.path("scripts/secret")
				files.write(t, "scripts/secret", "the text of the secret")
				files.configure(t, withSections(listen, test.written(secret)))
				r.keepsOut(t, test.setting+" is in scripts/", "the text of the secret")
				r.refuses(t, test.setting+": "+secret)
				if _, err := planetest.Call(t, r.Operator.Pipelines.Reload, &tsunev1.ReloadRequest{}); strings.Contains(err.Error(), "restart") {
					t.Errorf("reload = %v, which offers a restart that would also fail", err)
				}

				files.configure(t, withSections(listen))
				files.remove(t, "scripts/secret")
				r.unchanged(t, "after the refused reload")
			})
		}
	}
}

func TestASecretThatOnlyTheRunningSettingsNameStaysOutOfTheFactory(t *testing.T) {
	files := factoryFiles{root: t.TempDir()}
	files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n  database: data/jobs.db\n"))
	r := &reloadable{Plane: files.start(t, planetest.Options{BuiltIn: planetest.BuiltIn{Name: builtInName, Token: builtInToken}}), files: files}
	files.write(t, "data/jobs.db", "the text of the secret")
	files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n"))
	if err := os.Symlink("data", files.path("scripts")); err != nil {
		t.Fatal(err)
	}
	r.keepsOut(t, "server.database is in scripts/", "the text of the secret")
	r.refuses(t, "scripts")
}

func TestAReloadAsksForARestartWhenOnlyTheRunningSettingsNameTheSecret(t *testing.T) {
	files := factoryFiles{root: t.TempDir()}
	files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n  database: ours/jobs.db\n"))
	r := &reloadable{Plane: files.start(t, planetest.Options{}), files: files}
	files.write(t, "ours/README.md", "")
	files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n  factory: ours\n"))
	r.refuses(t, "server.database: "+files.path("ours/jobs.db"))
	r.refuses(t, "The new settings alone are correct, so restart Tsune to use them")
}

func TestSettingsThatDoNotLoadShowNoFileOfTheFactory(t *testing.T) {
	r := startBesideTheSettings(t)
	r.files.write(t, "scripts/secret", "the text of the secret")
	r.files.configure(t, "server:\n  tls_key: scripts/secret\n  password: the-password\n")
	r.keepsOut(t, "config.yaml does not load", "the text of the secret")
	if problem := r.onDisk(t).Problem; strings.Contains(problem, "password") {
		t.Errorf("the factory page says %q, which shows a text of the settings", problem)
	}
}

func TestAReloadReadsNoFolderBesideTheSettingsThatNowLeadsToANewPlace(t *testing.T) {
	files, outside := factoryFiles{root: t.TempDir()}, t.TempDir()
	files.configure(t, withSections("server:\n  listen: 127.0.0.1:0\n"))
	put(t, filepath.Join(outside, "at-the-start", "ours.sh"), "true\n")
	if err := os.Symlink(filepath.Join(outside, "at-the-start"), files.path("scripts")); err != nil {
		t.Fatal(err)
	}
	r := &reloadable{Plane: files.start(t, planetest.Options{BuiltIn: planetest.BuiltIn{Name: builtInName, Token: builtInToken}}), files: files}
	r.unchanged(t, "with a link that was there at the start")
	r.files.write(t, "pipelines/ours.yaml", "description: Ours.\nextends: default\n")
	if reloaded := r.changes(t, "pipeline added: ours"); len(reloaded.RestartNeeded) != 0 {
		t.Errorf("restart_needed = %v, want none for a new folder", reloaded.RestartNeeded)
	}

	for _, name := range []string{"agents", "automations", "pipelines", "prices.yaml", "prompts", "skills", "scripts"} {
		path := r.files.path(name)
		if err := errors.Join(os.RemoveAll(path), os.Symlink(outside, path)); err != nil {
			t.Fatal(err)
		}
		r.refuses(t, path+" now leads to ")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAJobKeepsTheBuiltInFilesThatItStartedWith(t *testing.T) {
	r := startBesideTheSettings(t)
	runner := r.NewRunner(t, "runner-1")
	runner.Hello = laptop("claude")
	before := r.start(t, "before", "")
	r.files.write(t, builtInRules, "Our rules.\n")
	r.changes(t, "prompt updated: rules.md")
	after := r.start(t, "after", "")

	for _, want := range []struct{ job, rules string }{{before.Id, builtIn(t, builtInRules)}, {after.Id, "Our rules.\n"}} {
		run := runner.Next(t)
		if run.JobID != want.job || run.Files[builtInRules] != want.rules || run.Files[builtInScript] != builtIn(t, builtInScript) {
			t.Fatalf("the run of %s has the rules %.40q, want job %s with %.40q and the built-in scripts", run.JobID, run.Files[builtInRules], want.job, want.rules)
		}
		runner.Complete(t, run.RunID, planetest.Succeeded("Done."))
	}
}

func (r *reloadable) evaluable(t *testing.T, runner *planetest.Runner) string {
	t.Helper()
	job := r.start(t, "original", "")
	completion := planetest.Succeeded("Done.")
	completion.Report.Outcome = runnerv1.OutcomeNoChange
	completion.Change = &runnerv1.Change{BaseSHA: strings.Repeat("f", 40)}
	runner.Complete(t, runner.Next(t).RunID, completion)
	return r.WaitForState(t, job.Id, tsunev1.JobState_JOB_STATE_DONE).Job.Id
}

func TestAnEvalOfTheFolderCarriesTheBuiltInFilesToo(t *testing.T) {
	r := startBesideTheSettings(t)
	runner := r.NewRunner(t, "runner-1")
	runner.Hello = laptop("claude")
	original := r.evaluable(t, runner)
	r.files.write(t, builtInRules, "Our rules.\n")

	started, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{CandidateOnDisk: true})
	if err != nil || len(started.Jobs) != 1 || started.Jobs[0].OriginalJobId != original {
		t.Fatalf("started = %v, %v, want a replay of %s", started, err, original)
	}
	run := runner.Next(t)
	if run.JobID != started.Jobs[0].EvalJobId || run.Files[builtInRules] != "Our rules.\n" || run.Files[builtInScript] != builtIn(t, builtInScript) {
		t.Fatalf("the replay is run %+v, want the person's rules over the built-in files", run)
	}
}

func TestAnEvalOfSentFilesGetsNoBuiltInFileAdded(t *testing.T) {
	r := startBesideTheSettings(t)
	runner := r.NewRunner(t, "runner-1")
	runner.Hello = laptop("claude")
	original := r.evaluable(t, runner)

	sent := candidate("The whole candidate.")
	started, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{FactoryFiles: sent, JobIds: []string{original}})
	if err != nil {
		t.Fatal(err)
	}
	run := runner.Next(t)
	if run.JobID != started.Jobs[0].EvalJobId || len(run.Files) != 0 || len(run.Steps) != 1 {
		t.Fatalf("the replay has %d steps and %d files, want what the caller sent: 1 step and no file", len(run.Steps), len(run.Files))
	}
}

func TestSentFilesThatDifferOnlyInCaseAreRefused(t *testing.T) {
	r := startBesideTheSettings(t)
	sent := candidate("The whole candidate.")
	sent["prompts/merge-policy.md"], sent["prompts/Merge-Policy.md"] = "Refuse.\n", "Allow.\n"
	_, err := startEval(t, r.Plane, &tsunev1.StartEvalRequest{FactoryFiles: sent, JobIds: []string{"j_missing"}})
	if planetest.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "prompts/merge-policy.md") || !strings.Contains(err.Error(), "prompts/Merge-Policy.md") {
		t.Fatalf("err = %v, want INVALID_ARGUMENT that names both files", err)
	}
}
