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
	opening Opening
}

func (b *falseBrowser) Open(_ context.Context, address string) Opening {
	b.opens = append(b.opens, address)
	return b.opening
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





  Merge?   Read and merge #212 on the forge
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
