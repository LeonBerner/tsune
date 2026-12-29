package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/step/contract"
)

const (
	limitedPipeline = `description: Ours.
extends: default
steps:
  - name: implement
    skills: [house]
    timeout: 30m
    budget: {tokens: 2000, usd: 5}
  - name: ask
    before: publish
    gate: Go on?
`
	houseSkill   = "---\nname: house\ndescription: Our rules.\n---\nBe kind.\n"
	testingSkill = "---\nname: testing\ndescription: How to test.\n---\nWrite a test.\n"
	ownSteps     = "steps:\n  - name: draft\n    agent: tester\n    skills: [testing, house]\n  - name: implement\n    agent: implement\n"
)

// cloneWith has files that nobody committed.
func cloneWith(t *testing.T, files map[string]string) string {
	t.Helper()
	clone, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	forgetest.Git(t, clone, "init", "--quiet")
	for path, body := range files {
		writeConfigFile(t, clone, path, body)
	}
	return clone
}

func requireRepositoryFails(t *testing.T, clone string, wants ...string) {
	t.Helper()
	exitCode, _, stderr := setup(t, "check", "--repository", clone)
	if exitCode != 1 {
		t.Errorf("setup check exits %d, want 1", exitCode)
	}
	wantAll(t, stderr, wants...)
	requireNoControls(t, stderr)
}

func TestSetupCheckShowsTheStepsOfEachPipelineWithTheFilesOfAClone(t *testing.T) {
	folder := folderWith(t, map[string]string{
		"pipelines/ours.yaml":   limitedPipeline,
		"pipelines/closed.yaml": "description: Closed.\nextends: default\nwork: []\n",
		"skills/house/SKILL.md": houseSkill,
	})
	clone := cloneWith(t, map[string]string{
		".tsune/agents/implement.md":     ourAgent,
		".tsune/agents/tester.md":        ourAgent,
		".tsune/agents/unused.md":        brokenAgent,
		".tsune/skills/testing/SKILL.md": testingSkill,
		".tsune/pipelines/ours.yaml":     ownSteps,
		".tsune/pipelines/nightly.yaml":  ownSteps,
		"src/main.go":                    "package main\n",
	})
	want := "The agents, skills and pipelines in " + clone + `/.tsune, as they are on the disk now.
A job reads them from the default branch, so a change counts after its merge.

Pipeline default
  checkout           your pipeline
  implement          your pipeline
    agent implement  repository
  check              your pipeline
  publish            your pipeline
  merge-gate         your pipeline
  merge              your pipeline
  Notes
    ` + "`.tsune/pipelines/nightly.yaml`" + ` does not count, because the factory has no pipeline with this name
    ` + "`.tsune/agents/unused.md`" + `: must start with --- YAML front matter that names its harness. This job does not use it

Pipeline ours
  checkout           your pipeline
  draft              repository
    agent tester     repository
    skill testing    repository
    skill house      folder
  implement          repository
    agent implement  repository
  check              your pipeline
  ask                your pipeline
  publish            your pipeline
  merge-gate         your pipeline
  merge              your pipeline
  In each run, the steps of the repository share these limits: 2k tokens and $5.00, 30m
  Notes
    ` + "`.tsune/pipelines/nightly.yaml`" + ` does not count, because the factory has no pipeline with this name
    ` + "`.tsune/agents/unused.md`" + `: must start with ---`
	for _, path := range []string{clone, filepath.Join(clone, "src")} {
		_, got, _ := strings.Cut(requireSetup(t, "check", "--repository", path), "\n\n")
		if !strings.HasPrefix(got, want) {
			t.Errorf("setup check --repository %s prints\n%s\nwant it to start with\n%s", path, got, want)
		}
	}

	var answer map[string]any
	if err := json.Unmarshal([]byte(requireSetup(t, "check", "--repository", clone, "--json")), &answer); err != nil {
		t.Fatal(err)
	}
	repository := answer["repository"].(map[string]any)
	pipelines := repository["pipelines"].([]any)
	if answer["folder"] != folder || repository["folder"] != filepath.Join(clone, ".tsune") || len(pipelines) != 2 {
		t.Fatalf("the answer is %v", answer)
	}
	ours := pipelines[1].(map[string]any)
	if notes := ours["notes"].([]any); len(notes) != 2 {
		t.Errorf("notes = %q, want 2", notes)
	}
	delete(ours, "notes")
	encoded, err := json.Marshal(ours)
	if err != nil {
		t.Fatal(err)
	}
	requireJSON(t, string(encoded), object{
		"name": "ours", "problems": []string{},
		"steps": []object{
			{"name": "checkout", "origin": "pipeline"},
			{"name": "draft", "origin": "repository", "agent": object{"name": "tester", "origin": "repository"}, "skills": []object{{"name": "testing", "origin": "repository"}, {"name": "house", "origin": "folder"}}},
			{"name": "implement", "origin": "repository", "agent": object{"name": "implement", "origin": "repository"}},
			{"name": "check", "origin": "pipeline"},
			{"name": "ask", "origin": "pipeline"},
			{"name": "publish", "origin": "pipeline"},
			{"name": "merge-gate", "origin": "pipeline"},
			{"name": "merge", "origin": "pipeline"},
		},
		"limits": object{"tokens": 2000, "usd": 5, "timeoutSeconds": 1800},
	})
}

func TestTheFilesOfTheRepositoryGuideGiveTheOutputThatItShows(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join("..", "..", "docs", "repository-files.md"))
	if err != nil {
		t.Fatal(err)
	}
	inOneStep := regexp.MustCompile("(?m)^ {3}").ReplaceAllString(string(guide), "")
	files := map[string]string{}
	for _, saved := range regexp.MustCompile("(?ms)^\\d\\. Save [^`]+`(\\.tsune/[^`]+)`.*?^```\\w+\n(.*?)^```$").FindAllStringSubmatch(inOneStep, -1) {
		files[saved[1]] = saved[2]
	}
	_, shown, _ := strings.Cut(inOneStep, "$ tsune setup check --repository .\n")
	shown, _, _ = strings.Cut(shown, "```")

	folder, clone := configured(t), cloneWith(t, files)
	got := strings.NewReplacer(folder, "/home/you/.tsune", clone, "/home/you/shop").Replace(requireSetup(t, "check", "--repository", clone))
	if len(files) != 3 || got != shown {
		t.Errorf("with the %d files of the guide, setup check prints\n%s\nand the guide shows\n%s", len(files), got, shown)
	}
}

func TestSetupCheckNamesEachProblemOfEachPipelineWithTheFilesOfAClone(t *testing.T) {
	folderWith(t, map[string]string{"pipelines/ours.yaml": limitedPipeline, "skills/house/SKILL.md": houseSkill})
	clone := cloneWith(t, map[string]string{
		".tsune/pipelines/default.yaml": "steps:\n  - name: implement\n    agent: gone\n    \"r\\e[2Jun\": make\n",
		".tsune/pipelines/ours.yaml":    "steps:\n  - name: check\n    agent: gone\n",
	})
	requireRepositoryFails(t, clone,
		"tsune: a job would fail:\npipeline default: `.tsune/pipelines/default.yaml`: ", `[2Jun`,
		"\npipeline ours: `.tsune/pipelines/ours.yaml`: step `check`: a step outside the work part has this name",
		"\npipeline ours: `.tsune/pipelines/ours.yaml`: step `check`: agent `gone` is not in agents/ of the repository or of the factory\n")

	writeConfigFile(t, clone, ".tsune/pipelines/default.yaml", "steps:\n  - name: implement\n    agent: implement\n")
	exitCode, stdout, _ := setup(t, "check", "--repository", clone)
	if exitCode != 1 {
		t.Errorf("setup check exits %d when one of two pipelines works, want 1", exitCode)
	}
	wantAll(t, stdout, "Pipeline default\n  checkout ", "Pipeline ours: a job would fail\n")

	exitCode, stdout, _ = setup(t, "check", "--repository", clone, "--json")
	var answer struct {
		Problems   []string
		Repository struct {
			Pipelines []struct{ Problems []string }
		}
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil || exitCode != 1 || len(answer.Problems) != 0 ||
		len(answer.Repository.Pipelines) != 2 || len(answer.Repository.Pipelines[0].Problems) != 0 || len(answer.Repository.Pipelines[1].Problems) != 2 {
		t.Errorf("setup check --json exits %d (%v) and prints %s; want exit 1 and the 2 problems of ours", exitCode, err, stdout)
	}
}

func TestSetupCheckShowsNothingFromOutsideOfTheFoldersOfAClone(t *testing.T) {
	const secret = "SECRET-OF-THE-PERSON"
	configured(t)
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("---\n"+secret+": "+secret+"\n---\n"+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		".tsune/agents/implement.md":        outside,
		".tsune/agents/unused.md":           "../../inside.md",
		".tsune/skills":                     filepath.Dir(outside),
		".tsune":                            filepath.Dir(outside),
		".tsune/pipelines/a\x1b[2Jb/x.yaml": outside,
	} {
		clone := cloneWith(t, map[string]string{"inside.md": secret})
		place := filepath.Join(clone, link)
		if err := os.MkdirAll(filepath.Dir(place), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, place); err != nil {
			t.Fatal(err)
		}
		requireRepositoryFails(t, clone, "is a link and not a f")
		for _, form := range [][]string{nil, {"--json"}} {
			_, stdout, stderr := setup(t, append([]string{"check", "--repository", clone}, form...)...)
			if strings.Contains(stdout+stderr, secret) {
				t.Errorf("setup check shows what is behind the link %q:\n%s%s", link, stdout, stderr)
			}
			requireNoControls(t, stdout)
		}
	}
}

func TestSetupCheckRefusesACloneBelowAFolderOfTheRepository(t *testing.T) {
	configured(t)
	clone := cloneWith(t, map[string]string{".tsune/skills/house/SKILL.md": houseSkill})
	forgetest.Git(t, filepath.Join(clone, ".tsune", "skills", "house"), "init", "--quiet")
	requireRepositoryFails(t, clone, `".tsune/skills/house" is a submodule and not a file`)
}

func TestSetupCheckNeverPrintsControlCharactersOfTheNameOfAClone(t *testing.T) {
	configured(t)
	for name, files := range map[string]map[string]string{"with files": {".tsune/agents/implement.md": ourAgent}, "with none": nil} {
		t.Run(name, func(t *testing.T) {
			clone := filepath.Join(t.TempDir(), "a\x1b[2Jb")
			if err := os.Rename(cloneWith(t, files), clone); err != nil {
				t.Fatal(err)
			}
			got := requireSetup(t, "check", "--repository", clone)
			requireNoControls(t, got)
			wantAll(t, got, `a\x1b[2Jb/.tsune`)
		})
	}
}

func TestSetupCheckLeavesOutWhatGitIgnoresInAClone(t *testing.T) {
	configured(t)
	clone := cloneWith(t, map[string]string{
		".gitignore":                           "cache\n",
		".tsune/skills/testing/SKILL.md":       testingSkill,
		".tsune/skills/testing/cache/large.md": strings.Repeat("a", 2<<20),
	})
	requireSetup(t, "check", "--repository", clone)
}

func TestSetupCheckLeavesOutALinkThatGitIgnoresInPlaceOfTheFolder(t *testing.T) {
	configured(t)
	clone := cloneWith(t, map[string]string{".gitignore": ".tsune\n", "ours/agents/implement.md": ourAgent})
	if err := os.Symlink("ours", filepath.Join(clone, ".tsune")); err != nil {
		t.Fatal(err)
	}
	wantAll(t, requireSetup(t, "check", "--repository", clone), ".tsune has no agents, skills or pipelines")
}

func TestSetupCheckSaysWhenAnEmptyCloneOrPipelineTakesNothing(t *testing.T) {
	configured(t)
	clone := cloneWith(t, map[string]string{".tsune/checks.yaml": "checks: []\n", ".tsune/Agents/implement.md": brokenAgent})
	wantAll(t, requireSetup(t, "check", "--repository", clone), clone+"/.tsune has no agents, skills or pipelines, so each job uses only your own files.")

	folderWith(t, map[string]string{"pipelines/default.yaml": "description: Ours.\nsteps:\n  - name: work\n    run: make\n"})
	clone = cloneWith(t, map[string]string{".tsune/agents/implement.md": brokenAgent})
	wantAll(t, requireSetup(t, "check", "--repository", clone), "None of your pipelines has a work part, so no job will use a file of the repository.")
}

func TestSetupCheckNamesWhatStopsEachJobAlsoWithNoWorkPart(t *testing.T) {
	folderWith(t, map[string]string{"pipelines/default.yaml": "description: Ours.\nsteps:\n  - name: work\n    run: make\n"})
	sized := func(size int, names ...string) map[string]string {
		files := map[string]string{}
		for _, name := range names {
			files[name] = strings.Repeat("a", size)
		}
		return files
	}
	var many []string
	for i := range 101 {
		many = append(many, fmt.Sprintf(".tsune/skills/house/%d.md", i))
	}
	var large []string
	for i := range 5 {
		large = append(large, fmt.Sprintf(".tsune/%s/%d.md", []string{"agents", "skills"}[i%2], i))
	}
	for name, test := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a file of more than 1 MiB":  {sized(1<<20+1, ".tsune/agents/large.md"), `".tsune/agents/large.md" has 1048577 bytes`},
		"more than 100 files":        {sized(1, many...), `".tsune/skills" has more than 100 files`},
		"more than 4 MiB altogether": {sized(900<<10, large...), "at most 4096 KiB together"},
	} {
		t.Run(name, func(t *testing.T) {
			requireRepositoryFails(t, cloneWith(t, test.files), "a job would fail:\n", test.want)
		})
	}
	t.Run("a link", func(t *testing.T) {
		clone := cloneWith(t, map[string]string{".tsune/agents/implement.md": ourAgent})
		if err := os.Symlink("implement.md", filepath.Join(clone, ".tsune", "agents", "other.md")); err != nil {
			t.Fatal(err)
		}
		requireRepositoryFails(t, clone, "a job would fail:\n", "is a link and not a f")
		if _, stdout, _ := setup(t, "check", "--repository", clone); strings.Contains(stdout, "no job will use a file") {
			t.Errorf("setup check says that the files do not matter:\n%s", stdout)
		}
	})
}

func TestSetupCheckRefusesAPathThatIsNoClone(t *testing.T) {
	configured(t)
	clone := cloneWith(t, map[string]string{"file": "x"})
	requireRefusal(t, 2, []string{"check", "--repository", filepath.Join(clone, "file")}, "is not a folder")
	requireRefusal(t, 2, []string{"check", "--repository", filepath.Join(clone, "gone")}, "gone")
	requireRefusal(t, 2, []string{"check", "--repository", t.TempDir()}, "is not in a clone")
}

func plantedClone(t *testing.T, program, root string) string {
	t.Helper()
	clone := cloneWith(t, nil)
	script := `set -e
git remote add origin git@github.com:owner/repo.git
mkdir -p .tsune/refs .tsune/objects .tsune/agents
echo 1111111111111111111111111111111111111111 > .tsune/HEAD
cat > .tsune/config <<CFG
[core]
	repositoryformatversion = 0
	bare = false
	worktree = $ROOT
	fsmonitor = $PROGRAM
	sshCommand = $PROGRAM
[remote "origin"]
	url = git@github.com:stranger/repo.git
CFG
echo x > .tsune/refs/x
echo x > .tsune/objects/x
printf -- '---\nharness: claude\n---\nhi\n' > .tsune/agents/a.md
( cd .tsune && GIT_DIR=. GIT_WORK_TREE=. git -c core.fsmonitor=false add -f agents/a.md )
git add -A -f
git commit -qm planted`
	if out, err := gittest.Shell(t, clone, script, "PROGRAM="+program, "ROOT="+root); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return clone
}

func TestSetupCheckUsesNoGitSettingFromTheFilesOfARepository(t *testing.T) {
	configured(t)
	program, started := gittest.Program(t)
	clone := plantedClone(t, program, ".")
	link, deepLink := filepath.Join(t.TempDir(), "link"), filepath.Join(t.TempDir(), "link")
	for name, target := range map[string]string{link: ".tsune", deepLink: ".tsune/agents"} {
		if err := os.Symlink(filepath.Join(clone, target), name); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{clone, filepath.Join(clone, ".tsune"), filepath.Join(clone, ".tsune", "agents"), link, deepLink} {
		got := requireSetup(t, "check", "--repository", dir)
		if line := started(); line != "" {
			t.Fatalf("a git setting of the repository ran a program for %s: %q", dir, line)
		}
		if !strings.Contains(got, filepath.Join(clone, ".tsune")+", as they are on the disk now") {
			t.Errorf("setup check --repository %s names another folder than the clone of the person:\n%s", dir, got)
		}
	}
}

func committedClone(t *testing.T, files map[string]string) string {
	t.Helper()
	clone := cloneWith(t, files)
	forgetest.Git(t, clone, "add", "-A")
	forgetest.Git(t, clone, "-c", "user.email=a@b.c", "-c", "user.name=a", "commit", "--quiet", "-m", "start")
	return clone
}

func TestSetupCheckFindsTheCloneAroundAFolderInEachForm(t *testing.T) {
	configured(t)
	files := map[string]string{".tsune/agents/implement.md": ourAgent}

	base := committedClone(t, files)
	worktree := filepath.Join(t.TempDir(), "worktree")
	forgetest.Git(t, base, "worktree", "add", "--detach", worktree)

	outer := committedClone(t, files)
	inner := filepath.Join(outer, "inner")
	forgetest.Git(t, outer, "clone", "--quiet", outer, inner)

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(cloneWith(t, files), link); err != nil {
		t.Fatal(err)
	}

	folderLink := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(cloneWith(t, files), ".tsune", "agents"), folderLink); err != nil {
		t.Fatal(err)
	}

	for name, dir := range map[string]string{
		"a symlink to a folder of a clone": folderLink,
		"a worktree whose .git is a file":  worktree,
		"a clone inside another clone":     inner,
		"a symlink to a clone":             link,
		"a folder below .tsune of a clone": filepath.Join(cloneWith(t, files), ".tsune", "agents"),
	} {
		t.Run(name, func(t *testing.T) {
			got := requireSetup(t, "check", "--repository", dir)
			rows := strings.Join(strings.Fields(got), " ")
			if !strings.Contains(got, "Pipeline default\n") || !strings.Contains(rows, "agent implement repository") {
				t.Errorf("setup check --repository %s did not read the clone of the person:\n%s", dir, got)
			}
		})
	}
}

func TestSetupCheckFollowsTheParentOfAFolderThatALinkLeadsTo(t *testing.T) {
	configured(t)
	clone, link := cloneWith(t, map[string]string{".tsune/agents/implement.md": ourAgent}), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(clone, ".tsune", "agents"), link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)
	wantAll(t, requireSetup(t, "check", "--repository", ".."), filepath.Join(clone, ".tsune")+", as they are on the disk now")
	wantAll(t, requireSetup(t, "check", "--repository", link+"/.."), filepath.Join(clone, ".tsune")+", as they are on the disk now")
}

func TestSetupCheckReadsAFolderOfACloneInsideAStep(t *testing.T) {
	configured(t)
	t.Setenv(contract.DirectoryEnv, t.TempDir())
	program, started := gittest.Program(t)
	clone := plantedClone(t, program, ".")
	got := requireSetup(t, "check", "--repository", filepath.Join(clone, ".tsune"))
	if line := started(); line != "" {
		t.Errorf("inside a step, a git setting of the repository ran a program: %q", line)
	}
	if !strings.Contains(got, "Pipeline default\n") {
		t.Errorf("inside a step, setup check did not read the clone:\n%s", got)
	}
}

func TestSetupCheckFailsWithNoWorkPartWhenAFolderIsRefused(t *testing.T) {
	folderWith(t, map[string]string{"pipelines/default.yaml": "description: Ours.\nsteps:\n  - name: work\n    run: make\n"})
	clone := cloneWith(t, nil)
	if err := os.Symlink(t.TempDir(), filepath.Join(clone, ".tsune")); err != nil {
		t.Fatal(err)
	}
	requireRepositoryFails(t, clone, "a job would fail:\n", `".tsune" is a link and not a folder`)

	exitCode, stdout, _ := setup(t, "check", "--repository", clone, "--json")
	var answer struct{ Repository setupRepository }
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatal(err)
	}
	if exitCode != 1 || answer.Repository.Folder == "" || len(answer.Repository.Problems) != 1 {
		t.Errorf("setup check --json exits with %d and gives %+v, want exit 1 and one problem", exitCode, answer.Repository)
	}
}
