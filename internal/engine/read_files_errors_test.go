package engine_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
	"github.com/LeonBerner/tsune/internal/forge/github"
	"github.com/LeonBerner/tsune/internal/githubapp"
	"github.com/LeonBerner/tsune/internal/jobs/record"
	"github.com/LeonBerner/tsune/internal/orchestrator"
)

const contentOfAFile = "THE CONTENT OF A FILE"

var (
	tokenOfTheForge = "ghs_" + strings.Repeat("a1B2", 9)
	urlWithALogin   = "https://x-access-token:hunter2hunter2@github.com/owner/repo.git"
)

func leaksNothing(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{tokenOfTheForge, "x-access-token", "hunter2", contentOfAFile} {
		if strings.Contains(text, secret) {
			t.Errorf("the text is %q, and it must not have %q", text, secret)
		}
	}
}

// failsOnCall makes the call with this number an error. The first call is 1.
func failsOnCall(fake *forgetest.Forge, number int, err error) {
	calls := 0
	fake.OnRead = func(context.Context, forgetest.RepositoryRead) error {
		if calls++; calls == number {
			return err
		}
		return nil
	}
}

func TestAnErrorOfTheForgeFailsTheJobWithItsReason(t *testing.T) {
	because := func(what string) error {
		return fmt.Errorf("%s (token %s) at %s", what, tokenOfTheForge, urlWithALogin)
	}
	for name, test := range map[string]struct {
		err  error
		says string
	}{
		"no right":          {forge.Classify(forge.Permanent, because("Resource not accessible by integration")), "access"},
		"not there":         {forge.Classify(forge.NotFound, because("The target couldn't be found")), "found"},
		"a server error":    {forge.Classify(forge.Transient, because("bad gateway")), "answer"},
		"too many requests": {forge.Classify(forge.RateLimited, because("API rate limit exceeded")), "requests"},
		"a timeout":         {forge.Classify(forge.Transient, fmt.Errorf("%w: %w", because("read"), context.DeadlineExceeded)), "answer"},
		"a plain timeout":   {context.DeadlineExceeded, "answer"},
		"an unknown error":  {because("unexpected end of JSON input"), "answer"},
	} {
		for call, what := range map[int]string{1: "Access", 2: "the first Folder", 4: "the last Folder"} {
			t.Run(name+", of "+what, func(t *testing.T) {
				e, fake := forgeEngine(t, workPipeline)
				pushes(fake, "owner/repo", firstCommit, filesNamed("compile"))
				failsOnCall(fake, call, test.err)
				job := newJob(t, e, record.NewJob{})
				stopsSaying(t, e, job, "owner/repo", test.says)
				leaksNothing(t, strings.Join(messages(t, e, job.ID), "\n"))
				if got := len(fake.RepositoryReads()); got != call {
					t.Errorf("%d calls, want no call after the error of call %d", got, call)
				}
				if got := reloaded(t, e, job).RepositoryFiles; got != "" || len(readsLogged(t, e, job)) != 0 {
					t.Errorf("the job holds the files %q after a read that failed", got)
				}

				fake.OnRead = nil
				signal(t, e, job, orchestrator.Rerun{By: "alice"})
				requireWorkOf(t, startsAt(t, e, ""), "compile")
			})
		}
	}
}

func TestAJobSaysThatGitHubRefusedTheApp(t *testing.T) {
	fakegh.Install(t, "tsune-bot")
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		status int
		says   string
	}{
		"the App has no access": {http.StatusNotFound, "refused"},
		"the login failed once": {http.StatusBadGateway, "did not answer"},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(test.status) }))
			t.Cleanup(server.Close)
			e := personEngine(t, workPipeline)
			setForges(e, forge.Forges{forge.GitHubHost: github.New(githubapp.New(1, key).WithBaseURL(server.URL, server.Client()))})
			stopsSaying(t, e, newJob(t, e, record.NewJob{}), "owner/repo", test.says)
		})
	}
}

func TestTheLogOfAFailedReadShowsNoSecret(t *testing.T) {
	for name, secret := range map[string]string{
		"a token":                 "token " + tokenOfTheForge,
		"an address with a login": "clone " + urlWithALogin,
	} {
		t.Run(name, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			log := &engineLog{}
			e.Log = log
			failsOnCall(fake, 1, forge.Classify(forge.Permanent, errors.New("refused\ntsune: "+secret)))
			job := newJob(t, e, record.NewJob{})
			stopsSaying(t, e, job, "access")
			leaksNothing(t, log.String())
			if line := log.String(); !strings.Contains(line, job.ID) || !strings.Contains(line, "refused") || strings.Count(line, "\n") != 1 {
				t.Errorf("the log is %q, want one line with the job and the reason", line)
			}
		})
	}
}

func TestFilesThatTsuneCannotTakeFailTheJobWithTheirName(t *testing.T) {
	big := contentOfAFile + strings.Repeat("a", forge.MaxFolderFileBytes)
	most := contentOfAFile + strings.Repeat("a", forge.MaxFolderFileBytes-len(contentOfAFile)-1)
	for name, test := range map[string]struct {
		files map[string]string
		mode  func(*forgetest.Forge)
		says  []string
	}{
		"a link": {map[string]string{"agents/implement.md": contentOfAFile}, func(fake *forgetest.Forge) {
			fake.SetMode("owner/repo", firstCommit, ".tsune/agents/implement.md", forgetest.ModeLink)
		}, []string{".tsune/agents/implement.md", "link"}},
		"a link in place of a folder": {map[string]string{"skills": contentOfAFile}, func(fake *forgetest.Forge) {
			fake.SetMode("owner/repo", firstCommit, ".tsune/skills", forgetest.ModeLink)
		}, []string{".tsune/skills", "link"}},
		"a submodule": {map[string]string{"skills/testing": contentOfAFile}, func(fake *forgetest.Forge) {
			fake.SetMode("owner/repo", firstCommit, ".tsune/skills/testing", forgetest.ModeSubmodule)
		}, []string{".tsune/skills/testing", "submodule"}},
		"a file above the limit that no step uses": {map[string]string{"skills/unused/big.txt": big}, nil, []string{".tsune/skills/unused/big.txt", "1 MiB"}},
		"files above the limit of all folders together": {map[string]string{
			"agents/a.md": most, "agents/b.md": most, "agents/c.md": most, "skills/d/d.txt": most + "a", "skills/d/SKILL.md": contentOfAFile,
		}, nil, []string{".tsune/skills/d/d.txt", "at most"}},
		"an agent that is not valid": {map[string]string{"agents/implement.md": "---\nharness: nothing\n---\n" + contentOfAFile}, nil, []string{".tsune/agents/implement.md", "harness"}},
	} {
		t.Run(name, func(t *testing.T) {
			e, fake := forgeEngine(t, workPipeline)
			pushes(fake, "owner/repo", firstCommit, test.files)
			if test.mode != nil {
				test.mode(fake)
			}
			job := newJob(t, e, record.NewJob{})
			stopsSaying(t, e, job, test.says...)
			leaksNothing(t, strings.Join(messages(t, e, job.ID), "\n"))
			if name != "an agent that is not valid" {
				says(t, lastMessage(t, e, job.ID), "owner/repo")
			}
		})
	}
}

func TestARepositoryThatTsuneCannotFindFailsItsJob(t *testing.T) {
	t.Run("no default branch", func(t *testing.T) {
		e, fake := forgeEngine(t, workPipeline)
		fake.SetBranch("owner/repo", "main", "")
		stopsSaying(t, e, newJob(t, e, record.NewJob{}), "owner/repo")
	})
	t.Run("no forge for its host", func(t *testing.T) {
		e, _ := forgeEngine(t, workPipeline)
		stopsSaying(t, e, newJob(t, e, record.NewJob{Repo: "codeberg.org/owner/repo"}), "codeberg.org/owner/repo", "no forge")
	})
}

func TestTheWholeReadOfARepositoryHasTwoMinutes(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	var ends []time.Time
	var first time.Time
	fake.OnRead = func(ctx context.Context, _ forgetest.RepositoryRead) error {
		if first.IsZero() {
			first = time.Now()
		}
		end, _ := ctx.Deadline()
		ends = append(ends, end)
		return nil
	}
	job := newJob(t, e, record.NewJob{})
	start := time.Now()
	advance(t, e, job.ID)
	if len(ends) != callsOfARead {
		t.Fatalf("%d calls, want %d", len(ends), callsOfARead)
	}
	for call, end := range ends {
		if end.Before(start.Add(2*time.Minute)) || end.After(first.Add(2*time.Minute)) || !end.Equal(ends[0]) {
			t.Errorf("call %d can take until %s, want 2 minutes from the start at %s for all calls", call+1, end, start)
		}
	}
}

func TestAStopDuringTheReadLeavesTheJobAsItWas(t *testing.T) {
	for call := 1; call <= callsOfARead; call++ {
		for name, answers := range map[string]func(context.Context) error{
			"the forge gives the end of the context": func(ctx context.Context) error { return ctx.Err() },
			"the forge gives an error of its own": func(context.Context) error {
				return forge.Classify(forge.Permanent, errors.New("signal: killed"))
			},
			"the forge answers": func(context.Context) error { return nil },
		} {
			t.Run(fmt.Sprintf("call %d, %s", call, name), func(t *testing.T) {
				e, fake := forgeEngine(t, workPipeline)
				pushes(fake, "owner/repo", firstCommit, filesNamed("compile"))
				before := newJob(t, e, record.NewJob{})
				before = reloaded(t, e, before)
				server, stop := context.WithCancel(t.Context())
				defer stop()
				calls := 0
				fake.OnRead = func(ctx context.Context, _ forgetest.RepositoryRead) error {
					if calls++; calls != call {
						return nil
					}
					stop()
					return answers(ctx)
				}
				_, _ = e.Advance(server, before.ID)
				if after := reloaded(t, e, before); !reflect.DeepEqual(after, before) {
					t.Fatalf("the job is %+v (%s), want it as before: %+v", after, lastMessage(t, e, before.ID), before)
				}
				hasNoRun(t, e, before)
				fake.OnRead = nil
				requireWorkOf(t, startsAt(t, e, ""), "compile")
			})
		}
	}
}

func TestOtherJobsGoOnWhileOneReads(t *testing.T) {
	e, fake := forgeEngine(t, workPipeline)
	pushes(fake, "owner/repo", firstCommit, filesNamed("slow"))
	pushes(fake, "owner/other", secondCommit, filesNamed("quick"))
	slow := newJob(t, e, record.NewJob{})
	went := 0
	fake.OnRead = func(_ context.Context, read forgetest.RepositoryRead) error {
		if !strings.HasSuffix(read.Repo, "owner/repo") {
			return nil
		}
		went++
		other := newJob(t, e, record.NewJob{Repo: "owner/other", SourceKey: fmt.Sprintf("other:%d", went)})
		advance(t, e, other.ID)
		if run := assign(t, e); run == nil || run.JobID != other.ID {
			t.Errorf("run = %+v, want one of the other job", run)
		}
		return nil
	}
	advance(t, e, slow.ID)
	if went != callsOfARead {
		t.Errorf("%d other jobs went on, want one in each of %d calls", went, callsOfARead)
	}
	requireWorkOf(t, startsAt(t, e, ""), "slow")
}
