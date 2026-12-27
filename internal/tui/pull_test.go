package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
)

const (
	pullPage = "https://github.com/harbor/web/pull/212"
	overSSH  = "Tsune opens no browser over SSH"
)

func readyPull() *tsunev1.Job {
	job := fiveJobs()[1]
	job.PullRequest.Url = pullPage
	return job
}

func failedWithPull() *tsunev1.Job {
	job := fiveJobs()[3]
	job.PullRequest = &tsunev1.PullRequest{Number: 212, Url: pullPage}
	return job
}

type falseBrowser struct {
	opens   []string
	takes   time.Duration
	opening Opening
}

func (b *falseBrowser) Open(ctx context.Context, address string) Opening {
	b.opens = append(b.opens, address)
	opening := b.opening
	waits(ctx, b.takes)
	return opening
}

func atThePull(t *testing.T, columns, rows int, opening Opening, jobs ...*tsunev1.Job) (*desk, *falseBrowser) {
	t.Helper()
	d, browser := newDesk(t, columns, rows, inboxOf(jobs...)), &falseBrowser{opening: opening}
	d.program.browser = browser
	return d, browser
}

func (b *falseBrowser) wantOpens(t *testing.T, want ...string) {
	t.Helper()
	if fmt.Sprint(b.opens) != fmt.Sprint(want) {
		t.Errorf("the browser gets %q, want %q", b.opens, want)
	}
}

func TestTheFirstScreenOfAReadyPullRequestLeadsToTheForge(t *testing.T) {
	person := sit(t, 80, 24, inboxOf(append(fiveJobs()[:1], append([]*tsunev1.Job{readyPull()}, fiveJobs()[2:]...)...)...))
	person.types(t, "1")
	person.wantScreen(t, `
  Kit needs you.  2 jobs wait for your answer            http://127.0.0.1:4711

  Add CSV export
  harbor/web   #212   Medium risk   waits 9m





  Merge?   Press o to open #212 on github.com
  The file has only the orders that are loaded, so a long list can miss some.

  Then 4
  1  Approve?     Backfill the region column                               14m
  2  Allow push?  Move uploads to the new bucket                            2m
  3  Failed       Speed up search                                          31m
  4  Over budget  Update dependencies                                       3h




  ────────────────────────────────────────────────────────────────────────────

  1-4 open   s skip   enter the whole question   o open #212   ? keys   q quit`)
}

func TestOOpensThePullRequestOfTheOpenJob(t *testing.T) {
	gate := gateJob("j_load", "Load the config", "harbor/web", time.Hour, "Read it.")
	gate.PullRequest = readyPull().PullRequest
	for name, job := range map[string]*tsunev1.Job{"a pull request": readyPull(), "a gate after an earlier run": gate} {
		t.Run(name, inBubble(func(t *testing.T) {
			d, browser := atThePull(t, 80, 40, Opening{Opened: true}, job)
			d.types(t, "o")
			d.wantSays(t, "Tsune sent pull request #212 to the browser")
			browser.wantOpens(t, pullPage)
		}))
	}
}

func TestAHeldKeyOpensThePageOneTime(t *testing.T) {
	inBubble(func(t *testing.T) {
		d, browser := atThePull(t, 80, 24, Opening{Opened: true}, readyPull())
		d.types(t, "o")
		d.passes(t, untilOpensAgain-time.Millisecond)
		for range 100 {
			d.types(t, "o")
			d.passes(t, 30*time.Millisecond)
		}
		browser.wantOpens(t, pullPage)
		d.passes(t, untilOpensAgain)
		d.types(t, "o")
		browser.wantOpens(t, pullPage, pullPage)
	})(t)
}

func TestWithNoBrowserTheScreenShowsAllOfTheAddress(t *testing.T) {
	inBubble(func(t *testing.T) {
		for _, columns := range []int{29, 80} {
			d, _ := atThePull(t, columns, 24, Opening{Reason: overSSH}, readyPull())
			before := d.sees()
			d.types(t, "o")
			d.wantSays(t, overSSH)
			if shown := strings.ReplaceAll(d.sees(), "\n", ""); !strings.Contains(shown, pullPage) {
				t.Errorf("%d columns: the screen does not have all of the address:\n%s", columns, d.sees())
			}
			if d.types(t, "esc"); d.sees() != before {
				t.Errorf("after esc the screen is\n%s\nwant\n%s", d.sees(), before)
			}
		}
	})(t)
}

func TestARefusedAddressStandsBehindABarWithItsHiddenSigns(t *testing.T) {
	inBubble(func(t *testing.T) {
		job := readyPull()
		job.PullRequest.Url = "https://github.com/\u202egnp"
		d, _ := atThePull(t, 80, 24, Opening{Unsafe: true, Reason: "Tsune opens only a plain https address of a page"}, job)
		d.types(t, "o")
		d.wantSays(t, `│ https://github.com/\u202egnp`)
	})(t)
}

func TestASecondPageOpensWhileTheFirstOneStillOpens(t *testing.T) {
	inBubble(func(t *testing.T) {
		other := failedWithPull()
		other.PullRequest = &tsunev1.PullRequest{Number: 207, Url: "https://github.com/harbor/web/pull/207"}
		d, browser := atThePull(t, 80, 24, Opening{Reason: overSSH}, readyPull(), other)
		browser.takes = time.Second
		d.types(t, "o", "s")
		browser.takes, browser.opening = 2*time.Second, Opening{Opened: true}
		d.types(t, "o")
		d.passes(t, 3*time.Second)
		browser.wantOpens(t, pullPage, other.PullRequest.Url)
		d.wantSays(t, "Tsune sent pull request #207 to the browser")
		d.wantNotSays(t, overSSH)
	})(t)
}

func TestAWindowTooSmallForTheAddressShowsNoPartOfIt(t *testing.T) {
	inBubble(func(t *testing.T) {
		job := readyPull()
		job.PullRequest.Url = "https://github.com/" + strings.Repeat("harbor/", 20) + "pull/212"
		d, _ := atThePull(t, 29, 9, Opening{Reason: overSSH}, job)
		d.types(t, "o")
		d.wantSays(t, "The window is too small for the address")
		d.wantNotSays(t, "github", "harbor/")
	})(t)
}

func TestAReasonAndALostConnectionWinOverASentPage(t *testing.T) {
	inBubble(func(t *testing.T) {
		job := gateWith(func(gate *tsunev1.Gate) { gate.ApprovalRefused = "The pipeline changed." })
		job.PullRequest = readyPull().PullRequest
		d := atTheQuestion(t, 80, 40, job)
		d.program.browser = &falseBrowser{opening: Opening{Opened: true}}
		d.types(t, "o")
		d.wantSays(t, "Nobody can approve this gate now")
		d.types(t, "esc")
		d.passes(t, untilOpensAgain)
		d.types(t, "o")
		d.gets(t, lostInbox(d.inbox))
		d.wantSays(t, "Tsune tries again")
	})(t)
}

func TestOnlyThePageOfAForgeOpens(t *testing.T) {
	for address, want := range map[string]string{
		pullPage: "github.com", "https://git.example.com:8443/group/web/pulls/212": "git.example.com:8443",
		"": "", "--help": "", "/etc/passwd": "", "github.com/a/b/pull/7": "", "file:///etc/passwd": "", "javascript:alert(1)": "", "vscode://file/etc/passwd": "",
		"https:///a/b": "", "https://github.com": "", "http://github.com/a/b/pull/7": "", "http://localhost:3000/a/b/pulls/1": "",
		"https://user:secret@github.com/a/b/pull/7": "", "https://github.com/a@b": "", "https://github.com/a?b=c": "", "https://github.com/%2e%2e": "",
		"https://github.com/$(touch x)": "", "https://github.com/a;b": "", "https://github.com/a b": "", pullPage + "\n--help": "",
		"https://github.com/\u202egnp": "", "https://g\u0456thub.com/a": "", "https://github.com/" + strings.Repeat("a", longestPage): "",
	} {
		if host, opens := PageHost(address); host != want || opens != (want != "") {
			t.Errorf("the host of %q is %q, %t, want %q", address, host, opens, want)
		}
	}
}
