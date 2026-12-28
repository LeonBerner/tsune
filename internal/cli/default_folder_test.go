package cli

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/fakegh"
)

const (
	theirSettings = "server:\n  listen: 127.0.0.1:0\ngithub:\n  handle: tsune-bot\n  repositories: [owner/app]\n"
	oldFactory    = "server:\n  listen: 127.0.0.1:0\n  factory: factory\ngithub:\n  handle: tsune-bot\n"
	ourPolicy     = "Each change needs a person.\n"
	ourSkill      = "---\nname: core\ndescription: Ours.\n---\nStart.\n"
)

func namesOfTheLoader(t *testing.T) []string {
	t.Helper()
	folder := t.TempDir()
	settings := writeConfigFile(t, folder, "config.yaml", "")
	writeConfigFile(t, folder, "strict/wrong", "")
	_, _, stderr := setup(t, "check", "--dir", filepath.Join(folder, "strict"), "--config", settings)
	_, list, _ := strings.Cut(stderr, "the factory folder holds only ")
	var names []string
	for name := range strings.SplitSeq(strings.TrimSpace(list), ", ") {
		names = append(names, strings.TrimSuffix(name, "/"))
	}
	if !slices.Contains(names, "pipelines") || !slices.Contains(names, "prompts") {
		t.Fatalf("the loader does not say which names it reads: %q", stderr)
	}
	return names
}

func oneFileOfEachName(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{
		"agents/security.md":     ourAgent,
		"automations/nightly.md": "---\nschedule: \"0 9 * * *\"\ntimezone: UTC\nrepo: owner/app\npipeline: default\n---\nLook.\n",
		"pipelines/ours.yaml":    ourPipeline,
		"prices.yaml":            "prices:\n  - {model: ours, input: 1, output: 2}\n",
		"prompts/house.md":       "Our house style.\n",
		"scripts/ours.sh":        "#!/bin/sh\n",
		"skills/ours/SKILL.md":   strings.ReplaceAll(ourSkill, "core", "ours"),
	}
	covered := map[string]bool{}
	for path := range files {
		name, _, _ := strings.Cut(path, "/")
		covered[name] = true
	}
	for _, name := range namesOfTheLoader(t) {
		if !covered[name] {
			t.Errorf("the loader also reads %s: add a file of it to this test", name)
		}
	}
	return files
}

func TestEachFactoryFileBesideTheSettingsIsInEffect(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	for name, folder := range map[string]func(t *testing.T) (folder string, flags []string){
		"in ~/.tsune": func(t *testing.T) (string, []string) { return newMachine(t), nil },
		"beside the file of --config": func(t *testing.T) (string, []string) {
			newMachine(t)
			folder := t.TempDir()
			return folder, []string{"--config", filepath.Join(folder, "config.yaml")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			folder, flags := folder(t)
			writeConfigFile(t, folder, "config.yaml", theirSettings)
			files := oneFileOfEachName(t)
			for path, body := range files {
				writeConfigFile(t, folder, path, body)
			}
			shown := requireSetup(t, append([]string{"show"}, flags...)...)
			for path := range files {
				if !strings.Contains(shown, "folder (new)      "+path+"\n") {
					t.Errorf("%s is not in effect:\n%s", path, shown)
				}
			}
			summary := "7 files from " + folder + ": adds 7\n"
			if checked := requireSetup(t, append([]string{"check"}, flags...)...); !strings.HasSuffix(checked, summary) {
				t.Errorf("setup check prints %q, want %q", checked, summary)
			}
			if log := mustRun(t, append([]string{"start", "--no-runner"}, flags...)...); !strings.Contains(log, "tsune: "+summary) {
				t.Errorf("the start log lacks %q:\n%s", summary, log)
			}
			if tried := mustRun(t, append([]string{"eval", "start", "--dry-run"}, flags...)...); !strings.Contains(tried, folder+" loads: 2 pipelines, 7 agents ") {
				t.Errorf("an eval of the default folder prints\n%s", tried)
			}
		})
	}
}

func TestAMachineWithNoSettingsTakesTheFactoryFilesOfItsFolder(t *testing.T) {
	folder := newMachine(t)
	writeConfigFile(t, folder, "agents/security.md", ourAgent)
	if checked := requireSetup(t, "check"); !strings.HasSuffix(checked, "1 file from "+folder+": adds agents/security.md\n") {
		t.Errorf("setup check prints %q, want the agent of the folder", checked)
	}
}

func TestAFolderThatServerFactoryNamesIsStrictAndTheOnlyOne(t *testing.T) {
	elsewhere := filepath.Join(t.TempDir(), "ours")
	for name, setting := range map[string]string{"a relative path": "ours", "an absolute path": elsewhere, "the old name": "factory"} {
		t.Run(name, func(t *testing.T) {
			fakegh.Install(t, "tsune-bot")
			directory := newMachine(t)
			writeConfigFile(t, directory, "config.yaml", strings.Replace(theirSettings, "server:\n", "server:\n  factory: "+setting+"\n", 1))
			folder := setting
			if !filepath.IsAbs(folder) {
				folder = filepath.Join(directory, folder)
			}
			writeConfigFile(t, folder, "agents/security.md", ourAgent)
			writeConfigFile(t, directory, "agents/beside.md", ourAgent)
			writeConfigFile(t, directory, "notes/todo.md", "x")

			summary := "1 file from " + folder + ": adds agents/security.md\n"
			if checked := requireSetup(t, "check"); !strings.HasSuffix(checked, summary) {
				t.Errorf("setup check prints %q, want %q", checked, summary)
			}
			if log := mustRun(t, "start", "--no-runner"); !strings.Contains(log, "tsune: "+summary) || strings.Contains(log, "notes") {
				t.Errorf("the start log lacks %q, or names a file of another folder:\n%s", summary, log)
			}

			writeConfigFile(t, folder, "notes/todo.md", "x")
			const problem = "\nnotes: nothing reads this name"
			requireRefusal(t, 1, []string{"check"}, problem)
			if code, output := run(t, "start", "--no-runner"); code == 0 || !strings.Contains(output, problem) {
				t.Errorf("start exits %d, want a refusal that names notes:\n%s", code, output)
			}
		})
	}
}

func warningLines(output string) (lines []string) {
	for line := range strings.Lines(output) {
		if strings.Contains(strings.ToLower(line), "warning") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestOneWarningHasEachNameThatNothingReadsBesideTheSettings(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	newMachine(t)
	folder := t.TempDir()
	config := writeConfigFile(t, folder, "server.yaml", strings.Replace(theirSettings, "server:\n", "server:\n  database: data/db/jobs.db\n", 1))
	writeConfigFile(t, folder, "runner.yaml", "data_directory: runs/here\ntoken_file: keys/runner.token\ncredentials:\n  - {name: AGENT_KEY, hosts: [api.example.test], file: agent.key}\nsandbox:\n  deny: [private]\n")
	for _, name := range []string{
		"config.yaml", "state/more", "data/old.db", "runs/here/file", "keys/runner.token", "agent.key", "private/file",
		".gitignore", ".git/config", "README.md", "LICENSE", "AGENTS.md", "agents/README.md",
	} {
		writeConfigFile(t, folder, name, "")
	}
	writeConfigFile(t, folder, "state/.gitignore", "*\n")
	server := startWith(t, "--config="+config)
	if lines := linesWith(server.log.String(), folder, "warning", "reads"); len(lines) != 0 {
		t.Errorf("a folder with only names that Tsune knows gives %q", lines)
	}
	if stderr := runApart(t, "setup", "check", "--config", config).stderr; stderr != "" {
		t.Errorf("setup check of such a folder gives %q", stderr)
	}
	if output := mustRun(t, "reload", "--config", config); len(warningLines(output)) != 0 {
		t.Errorf("a reload of such a folder gives\n%s", output)
	}

	const forged = "factory loads: 9 pipelines"
	unknown := []string{"notes", "prompt", "old.md", forged}
	for _, name := range []string{"notes/todo.md", "prompt/rules.md", "old.md", "x\n" + forged} {
		writeConfigFile(t, folder, name, "")
	}
	reloaded := mustRun(t, "reload", "--config", config)
	server.wait(t)
	for command, output := range map[string]string{
		"reload":      reloaded,
		"start":       runStartUntilListening(t, config),
		"setup check": runApart(t, "setup", "check", "--config", config).stderr,
	} {
		lines := slices.DeleteFunc(warningLines(output), func(line string) bool { return !strings.Contains(line, "notes") })
		if len(lines) != 1 {
			t.Errorf("%s gives %d warnings about the names, want one:\n%s", command, len(lines), output)
			continue
		}
		for _, name := range unknown {
			if !strings.Contains(lines[0], name) {
				t.Errorf("%s: the warning %q lacks %q", command, lines[0], name)
			}
		}
		for _, known := range []string{"server.yaml", "config.yaml", "state", "data", "runs", "keys", "agent.key", "private", ".git", "README", "LICENSE", "AGENTS"} {
			if strings.Contains(strings.ReplaceAll(lines[0], folder, ""), known) {
				t.Errorf("%s: the warning %q names %s", command, lines[0], known)
			}
		}
	}

	var answer struct{ Warnings []struct{ Path string } }
	checked := runApart(t, "setup", "check", "--json", "--config", config).stdout
	if err := json.Unmarshal([]byte(checked), &answer); err != nil || len(answer.Warnings) != len(unknown) {
		t.Errorf("setup check --json has the warnings %+v (%v), want one for each of %q", answer.Warnings, err, unknown)
	}
}

func TestNoPathThatASettingNamesGivesAWarning(t *testing.T) {
	for name, test := range map[string]struct {
		server, runner string
		files          []string
	}{
		"a database beside the settings": {server: "server:\n  database: jobs.db\n", files: []string{"jobs.db", "jobs.db-wal", "jobs.db-shm"}},
		"the TLS files":                  {server: "server:\n  tls_cert: tls.crt\n  tls_key: tls.key\n", files: []string{"tls.crt", "tls.key"}},
		"the key of the GitHub App":      {server: "github:\n  handle: bot\n  app: {id: 7, private_key_file: app/key.pem}\n", files: []string{"app/key.pem"}},
		"the paths of the sandbox":       {runner: "sandbox:\n  read: [docs]\n  write: [cache/go]\n", files: []string{"docs/file", "cache/go/file"}},
		"an absolute path":               {runner: "data_directory: FOLDER/runs\n", files: []string{"runs/file"}},
	} {
		t.Run(name, func(t *testing.T) {
			newMachine(t)
			folder := t.TempDir()
			config := writeConfigFile(t, folder, "config.yaml", test.server)
			writeConfigFile(t, folder, "runner.yaml", strings.ReplaceAll(test.runner, "FOLDER", folder))
			for _, path := range test.files {
				writeConfigFile(t, folder, path, "")
			}
			if stderr := runApart(t, "setup", "check", "--config", config).stderr; stderr != "" {
				t.Errorf("setup check gives %q, want no warning", stderr)
			}
		})
	}
}

func TestAServerThatRunsNoStepsStartsBesideABrokenRunnerFile(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	folder := newMachine(t)
	writeConfigFile(t, folder, "runner.yaml", "slots: [\n")
	mustRun(t, "start", "--no-runner")
	requireLoads(t, allLoaded)
}

func TestAnOldFactoryFolderWithFilesStopsTheStart(t *testing.T) {
	linked := func(t *testing.T, folder string) {
		t.Helper()
		outside := t.TempDir()
		writeConfigFile(t, outside, "prompts/merge-policy.md", ourPolicy)
		if err := os.Symlink(outside, filepath.Join(folder, "factory")); err != nil {
			t.Fatal(err)
		}
	}
	closed := func(t *testing.T, folder string) {
		t.Helper()
		if os.Geteuid() == 0 {
			t.Skip("root reads every folder")
		}
		old := filepath.Dir(writeConfigFile(t, folder, "factory/file", ""))
		if err := os.Chmod(old, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(old, 0o700) })
	}
	files := func(paths ...string) func(t *testing.T, folder string) {
		return func(t *testing.T, folder string) {
			t.Helper()
			for _, path := range paths {
				writeConfigFile(t, folder, "factory/"+path, ourPolicy)
			}
		}
	}
	for _, test := range []struct {
		name    string
		prepare func(t *testing.T, folder string)
		stops   bool
	}{
		{"a merge policy", files("prompts/merge-policy.md"), true},
		{"a file that the loader did not read", files("notes.txt"), true},
		{"a merge policy that has a copy in the new place", func(t *testing.T, folder string) {
			files("prompts/merge-policy.md")(t, folder)
			writeConfigFile(t, folder, "prompts/merge-policy.md", ourPolicy)
		}, true},
		{"a link to a folder with files", linked, true},
		{"a folder that Tsune cannot read", closed, true},
		{"an empty folder", func(t *testing.T, folder string) {
			if err := os.MkdirAll(filepath.Join(folder, "factory", "prompts"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"only a file of the Finder", files(".DS_Store"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fakegh.Install(t, "tsune-bot")
			folder := newMachine(t)
			writeConfigFile(t, folder, "config.yaml", theirSettings)
			test.prepare(t, folder)
			commands := [][]string{{"start", "--no-runner"}, {"setup", "check"}}
			if test.stops {
				commands = append(commands, []string{"start"}, []string{"eval", "start", "--dry-run"})
			}
			for _, command := range commands {
				code, output := run(t, command...)
				if !test.stops {
					if code != 0 || strings.Contains(output, "factory: factory") {
						t.Errorf("%s exits %d:\n%s", command, code, output)
					}
					continue
				}
				if code == 0 || strings.Contains(output, "listening on") {
					t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
				}
				wantAll(t, output, filepath.Join(folder, "factory"))
				if test.name != "a folder that Tsune cannot read" {
					wantAll(t, output, "server.factory: factory")
				}
			}
			if test.stops {
				wantAbsent(t, filepath.Join(folder, "state"))
			}
		})
	}
}

func TestAnOldFactoryFolderThatTheSettingsNameLoadsAsBefore(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	folder := newMachine(t)
	writeConfigFile(t, folder, "factory/prompts/merge-policy.md", ourPolicy)
	writeConfigFile(t, folder, "config.yaml", oldFactory)
	summary := "1 file from " + filepath.Join(folder, "factory") + ": replaces prompts/merge-policy.md\n"
	if checked := requireSetup(t, "check"); !strings.HasSuffix(checked, summary) {
		t.Errorf("setup check prints %q, want %q", checked, summary)
	}
	if got := requireSetup(t, "show", "prompts/merge-policy.md"); got != ourPolicy {
		t.Errorf("the merge policy in effect is %q", got)
	}
	mustRun(t, "start", "--no-runner")

	writeConfigFile(t, folder, "config.yaml", strings.Replace(oldFactory, "factory: factory", "factory: ours", 1))
	writeConfigFile(t, folder, "ours/prompts/rules.md", "Our rules.\n")
	mustRun(t, "start", "--no-runner")
}

func TestACommandThatReadsNoFactoryWorksBesideAnOldFactoryFolder(t *testing.T) {
	folder := newMachine(t)
	writeConfigFile(t, folder, "config.yaml", theirSettings)
	writeConfigFile(t, folder, "factory/prompts/merge-policy.md", ourPolicy)
	mustRun(t, "token", "list")
}

func TestNoSettingPutsASecretOrARunWhereTheLoaderReads(t *testing.T) {
	for name, test := range map[string]struct {
		setting, path string
		server        func(t *testing.T, folder string) string
		runner        string
	}{
		"the database": {"server.database", "skills/core", func(*testing.T, string) string {
			return "server:\n  database: skills/core/jobs.db\n"
		}, ""},
		"the database of the variable": {"server.database", "scripts", func(t *testing.T, folder string) string {
			t.Setenv(config.DatabaseURLEnv, filepath.Join(folder, "scripts", "jobs"))
			return ""
		}, ""},
		"the TLS key": {"server.tls_key", "scripts", func(*testing.T, string) string {
			return "server:\n  tls_cert: tls.crt\n  tls_key: scripts/tls.key\n"
		}, ""},
		"the key of the GitHub App": {"github.app", "scripts", func(t *testing.T, folder string) string {
			writeTestRSAKey(t, folder, "scripts/app.pem")
			return "github:\n  handle: bot\n  app: {id: 7, private_key_file: scripts/app.pem}\n"
		}, ""},
		"the command for the key of the GitHub App": {"github.app", "scripts", func(t *testing.T, folder string) string {
			writeTestRSAKey(t, folder, "scripts/app.pem")
			return "github:\n  handle: bot\n  app: {id: 7, private_key_command: [cat, " + filepath.Join(folder, "scripts", "app.pem") + "]}\n"
		}, ""},
		"the key for PostgreSQL": {"server.database", "scripts", func(_ *testing.T, folder string) string {
			return "server:\n  database: postgres://db.example.test/tsune?sslkey=" + filepath.Join(folder, "scripts", "db.key") + "\n"
		}, ""},
		"the passwords for PostgreSQL": {"server.database", "scripts", func(_ *testing.T, folder string) string {
			return "server:\n  database: postgres://db.example.test/tsune?passfile=" + filepath.Join(folder, "scripts", "pgpass") + "\n"
		}, ""},
		"the login of Kubernetes":  {"kubernetes.kubeconfig", "scripts", nil, "kubernetes: {context: c, secret: s, kubeconfig: scripts/kube}\n"},
		"the runs":                 {"data_directory", "skills/core", nil, "data_directory: skills/core\n"},
		"the runs, through a link": {"data_directory", "skills", nil, "data_directory: to-skills/core\n"},
		"the token of the runner":  {"token_file", "scripts", nil, "token_file: scripts/token\n"},
		"the file of a credential": {"AGENT_KEY", "prompts", nil, "credentials:\n  - {name: AGENT_KEY, hosts: [api.example.test], file: prompts/key.md}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			fakegh.Install(t, "tsune-bot")
			folder := newMachine(t)
			writeConfigFile(t, folder, "skills/core/SKILL.md", ourSkill)
			linkIn(t, "skills", filepath.Join(folder, "to-skills"))
			commands := [][]string{{"start"}, {"start", "--no-runner"}, {"setup", "check"}}
			if test.server != nil {
				writeConfigFile(t, folder, "config.yaml", test.server(t, folder))
			} else {
				writeConfigFile(t, folder, "state/runner.token", "fixture\n")
				writeConfigFile(t, folder, "runner.yaml", runnerWith(test.runner))
				commands = [][]string{{"start"}, {"setup", "check"}, {"runner", "start"}}
			}
			for _, command := range commands {
				code, output := run(t, command...)
				if code == 0 || strings.Contains(output, "listening on") || strings.Contains(output, "runner connecting to") {
					t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
				}
				wantAll(t, output, test.setting, filepath.Join(folder, test.path))
			}
		})
	}
}

func TestSetupEjectMakesTheFolderOfAFileBesideTheSettings(t *testing.T) {
	folder := configured(t)
	requireSetup(t, "eject", "prompts/merge-policy.md")
	if got := slices.Sorted(maps.Keys(contents(t, folder))); !slices.Equal(got, []string{"config.yaml", "prompts/merge-policy.md"}) {
		t.Errorf("after an eject, the folder has %q", got)
	}
}
