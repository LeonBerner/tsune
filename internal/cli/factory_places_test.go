package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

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
				writeConfigFile(t, folder, "config.yaml", strings.ReplaceAll(test.server, "FACTORY", factory))
				commands := [][]string{{"start"}, {"start", "--no-runner"}, {"setup", "check"}}
				if test.runner != "" {
					writeConfigFile(t, folder, "state/runner.token", "fixture\n")
					writeConfigFile(t, folder, "runner.yaml", unsandboxedRunner+strings.ReplaceAll(test.runner, "FACTORY", factory))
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
