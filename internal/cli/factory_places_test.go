package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/fakegh"
)

func TestNoSettingPutsASecretOrARunIntoAFolderThatServerFactoryNames(t *testing.T) {
	elsewhere := filepath.Join(t.TempDir(), "ours")
	const strictServer = "server:\n  factory: FACTORY\n"
	for name, test := range map[string]struct {
		setting, server, runner string
	}{
		"the database":                 {"server.database", strictServer + "  database: FACTORY/scripts/jobs.db\n", ""},
		"the database beside the rest": {"server.database", strictServer + "  database: FACTORY/jobs.db\n", ""},
		"the TLS key":                  {"server.tls_key", strictServer + "  tls_cert: tls.crt\n  tls_key: FACTORY/scripts/tls.key\n", ""},
		"the key of the GitHub App":    {"github.app", strictServer + "github:\n  handle: bot\n  app: {id: 7, private_key_file: FACTORY/scripts/app.pem}\n", ""},
		"the command for the key":      {"github.app", strictServer + "github:\n  handle: bot\n  app: {id: 7, private_key_command: [cat, NAMED/scripts/app.pem]}\n", ""},
		"the key for PostgreSQL":       {"server.database", strictServer + "  database: postgres://db.example.test/tsune?sslkey=NAMED/scripts/db.key\n", ""},
		"the login of Kubernetes":      {"kubernetes.kubeconfig", strictServer, "kubernetes: {context: c, secret: s, kubeconfig: FACTORY/scripts/kube}\n"},
		"the runs":                     {"data_directory", strictServer, "data_directory: FACTORY/skills/core\n"},
		"the runs, through a link":     {"data_directory", strictServer, "data_directory: to-factory/skills/core\n"},
		"the token of the runner":      {"token_file", strictServer, "token_file: FACTORY/scripts/token\n"},
		"the file of a credential":     {"AGENT_KEY", strictServer, "credentials:\n  - {name: AGENT_KEY, hosts: [api.example.test], file: FACTORY/prompts/key.md}\n"},
	} {
		for place, factory := range map[string]string{"beside the settings": "ours", "elsewhere": elsewhere} {
			t.Run(name+", "+place, func(t *testing.T) {
				fakegh.Install(t, "tsune-bot")
				folder := newMachine(t)
				named := factory
				if !filepath.IsAbs(named) {
					named = filepath.Join(folder, named)
				}
				writeConfigFile(t, named, "skills/core/SKILL.md", ourSkill)
				linkIn(t, named, filepath.Join(folder, "to-factory"))
				writeConfigFile(t, folder, "config.yaml", strings.NewReplacer("FACTORY", factory, "NAMED", named).Replace(test.server))
				commands := [][]string{{"start"}, {"start", "--no-runner"}, {"setup", "check"}}
				if test.runner != "" {
					writeConfigFile(t, folder, "state/runner.token", "fixture\n")
					writeConfigFile(t, folder, "runner.yaml", runnerWith(strings.ReplaceAll(test.runner, "FACTORY", factory)))
					commands = append(commands, []string{"runner", "start"})
				}
				for _, command := range commands {
					code, output := run(t, command...)
					if code == 0 || strings.Contains(output, "listening on") || strings.Contains(output, "runner connecting to") {
						t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
					}
					wantAll(t, output, test.setting, named)
				}
			})
		}
	}
}

func runnerWith(setting string) string {
	if strings.HasPrefix(setting, "kubernetes:") {
		return "control_plane: http://127.0.0.1:1\n" + setting
	}
	return unsandboxedRunner + setting
}

func TestARunnerWithSettingsElsewherePutsNoSecretIntoTheFolderOfThePerson(t *testing.T) {
	for name, test := range map[string]struct{ setting, body, theirs, closed string }{
		"the token":                             {"token_file", "token_file: FOLDER/scripts/gpu.token\n", "", "scripts"},
		"the runs":                              {"data_directory", "data_directory: FOLDER/skills/run\n", "", "skills"},
		"the token, in a folder that they name": {"token_file", "token_file: FOLDER/ours/gpu.token\n", "server:\n  factory: ours\n", "ours"},
		"the token, beside a folder that they name": {"", "token_file: FOLDER/scripts/gpu.token\n", "server:\n  factory: ours\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			fakegh.Install(t, "tsune-bot")
			folder, elsewhere := newMachine(t), t.TempDir()
			writeConfigFile(t, folder, "ours/README.md", "")
			writeConfigFile(t, folder, "config.yaml", test.theirs)
			writeConfigFile(t, folder, "scripts/gpu.token", "fixture\n")
			settings := writeConfigFile(t, elsewhere, "runner.yaml", unsandboxedRunner+strings.ReplaceAll(test.body, "FOLDER", folder))
			for _, command := range [][]string{{"runner", "start", "--config", settings}, {"start", "--config", filepath.Join(elsewhere, "config.yaml")}} {
				if command[0] == "start" {
					writeConfigFile(t, elsewhere, "config.yaml", "")
				}
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				out := &cancelOnListen{cancel: cancel}
				code := Execute(ctx, command, strings.NewReader(""), out, out, "test")
				cancel()
				output := out.body.String()
				if test.setting == "" {
					if strings.Contains(output, "holds factory files") {
						t.Errorf("%s refuses a path that is in no factory folder:\n%s", command, output)
					}
					continue
				}
				if code == 0 || strings.Contains(output, "listening on") || strings.Contains(output, "runner connecting to") {
					t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
				}
				wantAll(t, output, test.setting, filepath.Join(folder, test.closed))
			}
		})
	}
}

func TestTheSettingsFilesAreNoFactoryFiles(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	newMachine(t)
	named := t.TempDir()
	server := writeConfigFile(t, named, "scripts/config.yaml", "server:\n  factory: ..\n")
	runner := writeConfigFile(t, named, "scripts/runner.yaml", unsandboxedRunner+"token_file: "+writeConfigFile(t, t.TempDir(), "token", "fixture\n")+"\n")
	for _, command := range [][]string{{"start", "--config", server}, {"start", "--no-runner", "--config", server}, {"setup", "check", "--config", server}, {"runner", "start", "--config", runner}} {
		code, output := run(t, command...)
		if code == 0 || strings.Contains(output, "listening on") || strings.Contains(output, "runner connecting to") {
			t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
		}
		wantAll(t, output, "the settings file", "holds factory files")
	}
}

func TestTheOptionThatNamesAFactoryFolderReadsNoSecretOfTheSettings(t *testing.T) {
	folder := newMachine(t)
	named := filepath.Join(folder, "ours")
	writeConfigFile(t, named, "scripts/jobs.db", "")
	writeConfigFile(t, folder, "config.yaml", "server:\n  database: ours/scripts/jobs.db\n")
	for _, command := range [][]string{{"setup", "check", "--dir", named}, {"eval", "start", "--dry-run", "--factory", named}} {
		code, output := run(t, command...)
		if code == 0 {
			t.Errorf("%s exits 0, want a refusal:\n%s", command, output)
		}
		wantAll(t, output, "server.database", named)
	}
}

func TestTheSecondNameOfTheDiskOfAMacPutsNoSecretIntoTheFactory(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac has the second name")
	}
	folder := newMachine(t)
	home, err := filepath.EvalSymlinks(filepath.Dir(folder))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"scripts", "skills"} {
		writeConfigFile(t, folder, "config.yaml", "server:\n  database: /System/Volumes/Data"+filepath.Join(home, ".tsune", name, "jobs.db")+"\n")
		if name == "skills" {
			writeConfigFile(t, folder, "skills/core/SKILL.md", ourSkill)
		}
		requireRefusal(t, 1, []string{"check"}, "server.database", filepath.Join(folder, name))
	}
}

func TestStartJudgesThePathsOfItsRunnerByItsOwnFactoryFolder(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	newMachine(t)
	folder := t.TempDir()
	writeConfigFile(t, folder, "ours/README.md", "")
	writeConfigFile(t, folder, "config.yaml", "server:\n  factory: ours\n")
	writeConfigFile(t, folder, "runner.yaml", "sandbox:\n  enabled: false\ndata_directory: ours/runs\n")
	settings := writeConfigFile(t, folder, "server.yaml", "")
	mustRun(t, "setup", "check", "--config", settings)
	if output := mustRun(t, "start", "--config", settings); !strings.Contains(output, "listening on") {
		t.Errorf("start with server.yaml does not listen:\n%s", output)
	}
}

func TestARunnerSaysWhichFactoryFolderCountsWhenTheConfigDoesNotLoad(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	folder := newMachine(t)
	writeConfigFile(t, folder, "state/runner.token", "fixture\n")
	writeConfigFile(t, folder, "runner.yaml", unsandboxedRunner)
	const forge = "server:\n  factory: ours\nforges:\n  - {host: git.example.test, kind: forgejo, handle: bot, repositories: [a/b], token_env: OUR_FORGE_TOKEN}\n"
	for body, want := range map[string]int{forge: 1, "": 0} {
		writeConfigFile(t, folder, "config.yaml", body)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		out := &cancelOnListen{cancel: cancel}
		Execute(ctx, []string{"runner", "start"}, strings.NewReader(""), out, out, "test")
		cancel()
		if lines := linesWith(out.body.String(), "warning", "OUR_FORGE_TOKEN", "factory", folder); len(lines) != want {
			t.Errorf("with config.yaml %q, the warnings are %q, want %d:\n%s", body, lines, want, out.body.String())
		}
	}
}

func TestTheFileForTheTokenOfTheCommandsIsNoFactoryFile(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	folder := newMachine(t)
	writeConfigFile(t, folder, "config.yaml", "server:\n  database: postgres://db.example.test/tsune\ngithub:\n  handle: tsune-bot\n")
	code, output := run(t, "start", "--commands-token-file", filepath.Join(folder, "scripts", "token"))
	if code == 0 {
		t.Fatalf("start exits 0:\n%s", output)
	}
	wantAll(t, output, "--commands-token-file", filepath.Join(folder, "scripts"))
}

func TestANameBesideTheSettingsThatDiffersFromAFactoryNameOnlyInCaseStopsTheStart(t *testing.T) {
	for path, name := range map[string]string{"Prompts/merge-policy.md": "Prompts", "Prices.yaml": "Prices.yaml", "AGENTS/implement.md": "AGENTS"} {
		t.Run(name, func(t *testing.T) {
			fakegh.Install(t, "tsune-bot")
			folder := newMachine(t)
			writeConfigFile(t, folder, "config.yaml", theirSettings)
			writeConfigFile(t, folder, path, ourPolicy)
			want := []string{name + ": ", strings.ToLower(name), "only in case"}
			for _, command := range [][]string{{"start", "--no-runner"}, {"setup", "check"}} {
				code, output := run(t, command...)
				if code == 0 || strings.Contains(output, "listening on") {
					t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
				}
				wantAll(t, output, want...)
			}
		})
	}
}

func TestTheFolderOfAFileSystemCheckGivesNoWarning(t *testing.T) {
	folder := configured(t)
	writeConfigFile(t, folder, "lost+found/file", "")
	requireLoads(t, allLoaded)
}

func TestAnOldFactoryFolderWithOnlyAReadmeStopsTheStart(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	folder := newMachine(t)
	writeConfigFile(t, folder, "config.yaml", theirSettings)
	writeConfigFile(t, folder, "factory/README.md", "# Ours\n")
	for _, command := range [][]string{{"start", "--no-runner"}, {"setup", "check"}} {
		code, output := run(t, command...)
		if code == 0 || strings.Contains(output, "listening on") {
			t.Errorf("%s exits %d, want a refusal:\n%s", command, code, output)
		}
		wantAll(t, output, filepath.Join(folder, "factory"), "server.factory: factory")
	}
}

func TestSetupEjectWritesNothingBesideAnOldFactoryFolderWithFiles(t *testing.T) {
	folder := configured(t)
	writeConfigFile(t, folder, "factory/prompts/merge-policy.md", ourPolicy)
	requireRefusal(t, 2, []string{"eject", "prompts/rules.md"}, filepath.Join(folder, "factory"), "server.factory: factory")
	wantAbsent(t, filepath.Join(folder, "prompts"))
}

func TestSetupCheckAsJSONSaysWhyItWarns(t *testing.T) {
	folder := configured(t)
	writeConfigFile(t, folder, "notes/todo.md", "")
	var answer struct{ Warnings []setupWarning }
	if err := json.Unmarshal([]byte(requireSetup(t, "check", "--json")), &answer); err != nil {
		t.Fatal(err)
	}
	if len(answer.Warnings) != 1 || answer.Warnings[0].Path != "notes" || answer.Warnings[0].Reason != "unknown" {
		t.Errorf("warnings = %+v, want notes as unknown", answer.Warnings)
	}
}
