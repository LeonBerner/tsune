import { beforeEach, expect, test, vi } from "vitest";
import { loadScenario, now, respond } from "../../../e2e/fixtures.js";
import { connectFailure } from "@/testing/api";
import { AutomationService, getJob, job, JobListView, JobService, JobState, listJobs, MergeDecision, MergeRisk, PullRequestState, run, RunState } from "@/testing/fixtures";
import { type Api, fromFixtures, gateJob, serve, unary } from "@/testing/factory-scenario";
import { buttonNamed, click, eventually, fakeTime, openApp, pass, press, query, queryAll, setValue, soon } from "@/testing/dom";

beforeEach(() => { vi.spyOn(Date, "now").mockReturnValue(Date.parse(now)); });

const homeLink = () => query('nav[aria-label="Primary"] a[href="#/home"]');
const gateRow = () => `[data-inbox-gate="${gateJob.id}"]`;
const decisions = (api: Api) => unary.flatMap(method => api.calls(method)).filter(call => call.http === "POST").map(call => ({ method: call.http, url: call.url, body: call.wire }));
const inboxCalls = (api: Api) => api.calls(JobService.method.listJobs).filter(call => call.request.view === JobListView.INBOX);

test("Home lists the gate I can decide and the job I started that failed, and the nav counts them on Home", async () => {
  const api = serve();
  await openApp("#/home");
  await eventually(() => expect(document.querySelector("h1")?.textContent).toBe("2 jobs need you, 1 is on the line"));
  await eventually(() => query(gateRow()));
  expect(queryAll("[data-inbox-failed]").map(row => row.dataset.inboxFailed), "a failed job someone else started is not mine").toStrictEqual(["j_failed"]);
  expect(homeLink().getAttribute("aria-label")).toBe("Home, 2 waiting on you");
  expect(homeLink().getAttribute("aria-current")).toBe("page");
  expect(query("[data-inbox-count]", homeLink()).textContent).toBe("2");
  expect(query(gateRow()).textContent).toMatch(/Apply this backfill to production\?/);
  expect(inboxCalls(api)[0].wire).toStrictEqual({ view: "JOB_LIST_VIEW_INBOX" });
});

test("a gate approved from the inbox sends the decision with its reason and leaves the inbox", async () => {
  const api = serve();
  await openApp("#/home");
  await eventually(() => query(gateRow()));
  const gate = query(gateRow());
  const reason = query<HTMLInputElement>("input", gate);
  expect(query(`label[for="${reason.id}"]`).textContent).toBe(`Reason for ${gateJob.title}`);
  await setValue(reason, "Checked the plan with the DBA");
  await click(buttonNamed("Approve", gate));

  await eventually(() => expect(document.querySelector(gateRow())).toBe(null));
  expect(decisions(api)).toStrictEqual([{ method: "POST", url: "/api/tsune.v1.JobService/ApproveGate", body: { jobId: "j_gate", reason: "Checked the plan with the DBA", runId: "run_gate_1" } }]);
  await eventually(() => expect(homeLink().getAttribute("aria-label")).toBe("Home, 1 waiting on you"));
});

test("a gate denied from the inbox sends a denial", async () => {
  const api = serve();
  await openApp("#/home");
  await eventually(() => query(gateRow()));
  await click(buttonNamed("Deny", query(gateRow())));
  await eventually(() => expect(document.querySelector(gateRow())).toBe(null));
  expect(decisions(api)).toStrictEqual([{ method: "POST", url: "/api/tsune.v1.JobService/DenyGate", body: { jobId: "j_gate", runId: "run_gate_1" } }]);
});

test("a decision the API refuses stays in the inbox with the reason it failed", async () => {
  serve().on(JobService.method.approveGate, () => connectFailure("failed_precondition", "The gate was already decided."));
  await openApp("#/home");
  await eventually(() => query(gateRow()));
  await click(buttonNamed("Approve", query(gateRow())));
  await eventually(() => expect(document.querySelector('[data-inbox-gate] [role="alert"]')?.textContent).toBe("The gate was already decided."));
});

for (const name of ["Approve", "Deny"]) {
  test(`with no live updates, a refused ${name} on Home brings the row to the gate where the job waits`, async () => {
    const waiting = (runId: string, step: string) => listJobs({ jobs: [job({ id: "j_gate", title: gateJob.title, state: JobState.WAITING, updatedAt: "2026-06-01T11:21:26.8Z", gate: { runId, step, waitingSince: "2026-06-01T11:21:26.8Z" } })] });
    let answer = waiting("run_gate_1", "approve-migration");
    const refuse = () => connectFailure("failed_precondition", "the job ran again since you read this gate; read the gate again");
    const api = serve().on(JobService.method.listJobs, () => answer).on(JobService.method.approveGate, refuse).on(JobService.method.denyGate, refuse);
    api.refuse(JobService.method.watchJobs, () => connectFailure("unavailable", "the stream is down"));
    await openApp("#/home");
    await eventually(() => expect(query(gateRow()).textContent).toMatch(/approve-migration/));
    answer = waiting("run_gate_2", "approve-production");
    await click(buttonNamed(name, query(gateRow())));
    await eventually(() => expect(query(gateRow()).textContent).toMatch(/approve-production/));
    expect(query('[role="alert"]', query(gateRow())).textContent, "the person still sees why their decision did not count").toMatch(/ran again since you read this gate/);
  });
}

for (const name of ["Approve", "Deny"]) {
  test(`with no live updates, ${name} on Home counts at a gate that replaced another one only after a pause`, async () => {
    const waiting = (runId: string, step: string) => listJobs({ jobs: [job({ id: "j_gate", title: gateJob.title, state: JobState.WAITING, updatedAt: "2026-06-01T11:21:26.8Z", gate: { runId, step, waitingSince: "2026-06-01T11:21:26.8Z" } })] });
    let runId = "run_gate_1";
    const decide = (request: { runId: string }) => request.runId === runId ? {} : connectFailure("failed_precondition", "the job ran again since you read this gate; read the gate again");
    const api = serve().on(JobService.method.listJobs, () => waiting(runId, `step-of-${runId}`)).on(JobService.method.approveGate, decide).on(JobService.method.denyGate, decide);
    api.refuse(JobService.method.watchJobs, () => connectFailure("unavailable", "the stream is down"));
    await openApp("#/home");
    await eventually(() => expect(query(gateRow()).textContent).toMatch(/run_gate_1/));
    fakeTime(Date.parse(now));
    runId = "run_gate_2";
    const decided = () => [...new Set(decisions(api).map(({ body }) => body.runId))];
    await click(buttonNamed(name, query(gateRow())));
    await soon(() => expect(query(gateRow()).textContent).toMatch(/run_gate_2/));
    await click(buttonNamed(name, query(gateRow())));
    await pass(400);
    await click(buttonNamed(name, query(gateRow())));
    expect(decided()).toStrictEqual(["run_gate_1"]);

    await pass(2000);
    await click(buttonNamed(name, query(gateRow())));
    expect(decided()).toStrictEqual(["run_gate_1", "run_gate_2"]);
  });
}

test("a viewer has nothing to decide: no count, no buttons, and words that say why", async () => {
  serve("viewer");
  await openApp("#/home");
  await eventually(() => expect(document.querySelector('[data-slot="empty-state"]')?.textContent || "").toMatch(/Gates wait for an operator or an admin/));
  expect(document.querySelector("[data-inbox-gate]")).toBe(null);
  expect(homeLink().querySelector("[data-inbox-count]")).toBe(null);
  expect(homeLink().getAttribute("aria-label"), "the link is just Home").toBe(null);
});

test("with nothing waiting the inbox says what belongs there", async () => {
  serve("no-jobs");
  await openApp("#/home");
  await eventually(() => expect(document.querySelector('[data-slot="empty-state"]')?.textContent || "").toMatch(/Nothing waits on you/));
  expect(homeLink().querySelector("[data-inbox-count]")).toBe(null);
});

test("Home says that the inbox has more jobs than it shows, and links to Jobs", async () => {
  serve().on(JobService.method.listJobs, ({ view }) => listJobs({ jobs: [gateJob], hasMore: view === JobListView.INBOX }));
  await openApp("#/home");
  await eventually(() => query("[data-inbox-more]"));
  expect(document.querySelector(gateRow())).not.toBe(null);
  expect(query("[data-inbox-more]").textContent).toBe("More jobs can need you than Home shows. To find the rest, open Jobs and choose a project.");
  expect(query("[data-inbox-more] a").getAttribute("href")).toBe("#/jobs");
  expect(query("h1").textContent).toMatch(/^At least 1 job needs you/);
});

test("Home does not say that nothing waits on me when the inbox has more jobs than it shows", async () => {
  serve().on(JobService.method.listJobs, ({ view }) => listJobs({ jobs: [], hasMore: view === JobListView.INBOX }));
  await openApp("#/home");
  await eventually(() => query("[data-inbox-more]"));
  expect(document.body.textContent).not.toMatch(/Nothing waits on you|none need you/);
});

test("a new install's Home lists each setup problem with the page that fixes it, and the nav counts them", async () => {
  serve("empty");
  await openApp("#/");
  await eventually(() => expect(query("h1").textContent).toBe("3 setup problems need you, no jobs are on the line"));
  expect(window.location.hash, "Home stays the start page").toBe("#/");
  const rows = queryAll("[data-inbox-setup]");
  expect(rows.map(row => row.dataset.inboxSetup)).toStrictEqual(["GitHub", "Runner", "Projects"]);
  expect(rows[1].textContent).toMatch(/Needs setting up.*No runner has connected yet\. Start one with tsune runner start/);
  expect(rows.map(row => [...row.querySelectorAll("a")].map(link => [link.textContent?.replace(" (opens in a new tab)", ""), link.getAttribute("href")]))).toStrictEqual([
    [["Open GitHub settings", "#/settings/integrations/github"], ["Read how", "https://github.com/LeonBerner/tsune/blob/main/docs/github-app.md"]],
    [["Open Runners", "#/runners"]],
    [["Open Projects settings", "#/settings/projects"]],
  ]);
  expect(homeLink().getAttribute("aria-label")).toBe("Home, 3 waiting on you");
});

test("an inbox that fails to load says so and retries", async () => {
  const api = serve("error");
  await openApp("#/home");
  await eventually(() => expect(document.querySelector('[data-slot="error-banner"]')?.textContent || "").toMatch(/Couldn’t load jobs/));
  const before = inboxCalls(api).length;
  await click(buttonNamed("Retry"));
  await eventually(() => expect(inboxCalls(api).length > before).toBeTruthy());
});

const lamps = (row: HTMLElement) => queryAll('[data-slot="step-lamp"]', row).map(lamp => [lamp.firstChild?.nextSibling?.textContent, lamp.dataset.andon]);

test("Home heads its page with what needs me and what is on the line, and shows each job on the line with its steps as lamps", async () => {
  fromFixtures();
  await openApp("#/home");
  await eventually(() => expect(query("h1").textContent).toBe("3 jobs need you, 3 are on the line"));
  expect(homeLink().getAttribute("aria-label"), "the nav counts what Needs you lists").toBe("Home, 3 waiting on you");
  const line = (id: string) => query(`[data-home-line="${id}"]`);
  await eventually(() => expect(line("j_running").getAttribute("aria-busy")).toBe(null));
  expect(queryAll("[data-home-line]").map(row => row.dataset.homeLine), "a runner's jobs, then CI, then the queue").toStrictEqual(["j_running", "j_rate_limit", "j_queued"]);
  expect(lamps(line("j_running")), "the step its runner is on is running").toStrictEqual([["checkout", "done"], ["implement", "running"], ["check", "queued"], ["publish", "queued"], ["merge-gate", "queued"], ["merge", "queued"]]);
  expect(line("j_running").textContent).toMatch(/Running·acme\/api·implement/);
  expect(line("j_rate_limit").textContent).toMatch(/^Rate limit the password reset endpoint.*Waiting for CI/);
  expect(query<HTMLAnchorElement>("a.pr-chip", line("j_rate_limit")).href, "with its pull request").toBe("https://github.com/acme/api/pull/2056");
  expect(line("j_queued").textContent).toMatch(/Waiting for a runner with Codex/);
});

test("Home lists what shipped today with its pull request and spend, and leaves yesterday's out", async () => {
  fromFixtures();
  await openApp("#/home");
  await eventually(() => expect(queryAll("[data-home-shipped]").map(row => row.dataset.homeShipped)).toStrictEqual(["j_done", "j_dep_bump"]));
  const shipped = query('[data-home-shipped="j_done"]');
  await eventually(() => expect(shipped.textContent).toMatch(/\$1\.70/));
  expect(query<HTMLAnchorElement>('a[data-slot="status-badge"]', shipped).href).toBe("https://github.com/acme/api/pull/2041");
});

test("Needs you shows a held pull request with its risk and a link to it, and a failure with the step it stopped at", async () => {
  fromFixtures();
  await openApp("#/home");
  await eventually(() => query('[data-inbox-hold="j_review"]'));
  const hold = query('[data-inbox-hold="j_review"]');
  expect(query("[data-risk]", hold).textContent).toBe("Medium risk");
  expect(hold.textContent).toMatch(/someone who owns billing should confirm/);
  const review = query<HTMLAnchorElement>("a[target=_blank]", hold);
  expect([review.textContent, review.href]).toStrictEqual(["Review pull request #1287 (opens in a new tab)", "https://github.com/acme/web/pull/1287"]);
  expect(queryAll("[data-inbox-gate], [data-inbox-hold], [data-inbox-failed]").map(row => row.dataset.inboxGate ?? row.dataset.inboxHold ?? row.dataset.inboxFailed), "gates, then held pull requests, then my failures").toStrictEqual(["j_gate", "j_review", "j_failed"]);
  await eventually(() => expect(query('[data-inbox-failed="j_failed"]').textContent).toMatch(/checkout.*target base branch 'release\/2026\.06/));
});

test("a held pull request merges from Home once the dialog has read why it waits", async () => {
  const fixtures = loadScenario("factory");
  let answer = () => {};
  const read = new Promise<void>(resolve => { answer = resolve; });
  const api = fromFixtures()
    .on(JobService.method.mergePullRequest, () => ({}))
    .on(JobService.method.getJob, async (_, call) => {
      await read;
      const { status, body } = respond(fixtures, call.http, call.url);
      return Response.json(body, { status });
    });
  await openApp("#/home");
  await eventually(() => query('[data-inbox-hold="j_review"]'));
  await click(buttonNamed("Merge", query('[data-inbox-hold="j_review"]')));
  const dialog = () => query("[data-merge-dialog]");
  expect(buttonNamed("Merge pull request", dialog()).disabled, "Merge waits for the reason").toBe(true);
  answer();
  await eventually(() => expect(query("[data-merge-hold]", dialog()).textContent).toMatch(/^Left open: merge gate requires human review \(medium risk\): Touches the delivery retry query/));
  expect(buttonNamed("Merge pull request", dialog()).disabled).toBe(false);
  expect(query("h2", dialog()).textContent).toBe("Merge pull request #1287");

  await click(buttonNamed("Merge pull request", dialog()));
  await eventually(() => expect(document.querySelector("[data-merge-dialog]")).toBe(null));
  expect(api.calls(JobService.method.mergePullRequest).map(call => call.wire)).toStrictEqual([{ jobId: "j_review", headSha: "5c0f3b9a7e21d4866b1f0c9de8a27354f1b6d90e" }]);
});

const readCommit = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d";
const nextCommit = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432";
const reviewed = (decision: MergeDecision, risk: MergeRisk, reason: string, init: Parameters<typeof job>[0] = {}) => job({
  id: "j_review", title: "Drop the legacy column", state: JobState.PR_READY, repository: "acme/web", source: "web", updatedAt: "2026-06-01T10:58:20Z",
  pullRequest: { number: 1287, state: PullRequestState.OPEN, url: "https://github.com/acme/web/pull/1287" }, mergeGate: { decision, risk, reason }, ...init,
});
const beforeRerun = () => reviewed(MergeDecision.APPROVE, MergeRisk.LOW, "Adds one column.");
const openFromHome = async (detail: () => ReturnType<typeof getJob>) => {
  const api = serve()
    .on(JobService.method.listJobs, () => listJobs({ jobs: [beforeRerun()] }))
    .on(JobService.method.getJob, detail)
    .on(JobService.method.mergePullRequest, () => ({}));
  api.refuse(JobService.method.watchJobs, () => connectFailure("unavailable", "the stream is down"));
  await openApp("#/home");
  await eventually(() => query('[data-inbox-hold="j_review"]'));
  await click(buttonNamed("Merge", query('[data-inbox-hold="j_review"]')));
  return api;
};
const mergeDialog = () => query("[data-merge-dialog]");

test("on a Home that is old, the dialog shows the verdict on the commit that it names", async () => {
  await openFromHome(() => getJob({
    job: reviewed(MergeDecision.HUMAN_REVIEW, MergeRisk.HIGH, "Drops a column."),
    runs: [run({ id: "run_2", state: RunState.SUCCEEDED, headSha: readCommit }), run({ id: "run_4", state: RunState.SUCCEEDED, headSha: nextCommit })],
    hold: "Left open: merge gate requires human review (high risk): Drops a column.",
  }));
  await eventually(() => expect(mergeDialog().textContent).toContain(nextCommit.slice(0, 7)));
  expect(query("[data-merge-decision]", mergeDialog()).textContent).toBe("Human review");
  expect(query("[data-risk]", mergeDialog()).textContent).toMatch(/high/i);
});

test("on a Home that is old, Merge does nothing while the job waits for a new verdict", async () => {
  const api = await openFromHome(() => getJob({
    job: reviewed(MergeDecision.UNSPECIFIED, MergeRisk.UNSPECIFIED, "", { state: JobState.RUNNING }),
    runs: [run({ id: "run_2", state: RunState.SUCCEEDED, headSha: readCommit }), run({ id: "run_4", state: RunState.RUNNING, headSha: nextCommit })],
  }));
  await eventually(() => expect(document.querySelector("[data-merge-dialog]")?.querySelector("[data-merge-hold], [role=alert], [data-slot=error-banner]") ?? null).not.toBe(null));
  await click(buttonNamed("Merge pull request", mergeDialog()));
  expect(api.calls(JobService.method.mergePullRequest)).toStrictEqual([]);
});

test("a merge that is refused because the job ran again keeps the dialog on Home open with the reason", async () => {
  let ranAgain = false;
  const api = await openFromHome(() => ranAgain
    ? getJob({ job: reviewed(MergeDecision.UNSPECIFIED, MergeRisk.UNSPECIFIED, "", { state: JobState.RUNNING }), runs: [run({ id: "run_2", state: RunState.SUCCEEDED, headSha: readCommit }), run({ id: "run_3", state: RunState.RUNNING })] })
    : getJob({ job: beforeRerun(), runs: [run({ id: "run_2", state: RunState.SUCCEEDED, headSha: readCommit })], hold: "Left open." }));
  await eventually(() => expect(mergeDialog().textContent).toContain(readCommit.slice(0, 7)));
  ranAgain = true;
  api.on(JobService.method.listJobs, () => listJobs({ jobs: [] }));
  api.on(JobService.method.mergePullRequest, () => connectFailure("failed_precondition", "job j_review has no pull request that waits for a person"));
  await click(buttonNamed("Merge pull request", mergeDialog()));
  await eventually(() => buttonNamed("Retry", mergeDialog()));
  await new Promise(resolve => setTimeout(resolve, 100));
  expect(mergeDialog().textContent).toMatch(/Couldn’t merge\. Job j_review has no pull request that waits for a person/);
});

test("another commit has its pause also when the dialog knew no commit for a moment", async () => {
  const heldAt = (headSha: string) => getJob({ job: beforeRerun(), runs: [run({ id: "run_2", state: RunState.SUCCEEDED, headSha })], hold: "Left open." });
  let shown = heldAt(readCommit);
  const api = await openFromHome(() => shown);
  await eventually(() => expect(mergeDialog().textContent).toContain(readCommit.slice(0, 7)));
  shown = getJob({ job: beforeRerun() });
  api.on(JobService.method.mergePullRequest, () => connectFailure("failed_precondition", "no pull request waits"));
  await click(buttonNamed("Merge pull request", mergeDialog()));
  await eventually(() => buttonNamed("Retry", mergeDialog()));
  shown = heldAt(nextCommit);
  await click(buttonNamed("Retry", mergeDialog()));
  await eventually(() => expect(mergeDialog().textContent).toContain(nextCommit.slice(0, 7)));
  await click(buttonNamed("Merge pull request", mergeDialog()));
  expect(api.calls(JobService.method.mergePullRequest).map(call => call.wire.headSha)).toStrictEqual([readCommit]);
});

test("the side column counts the runners that hold a job, sums up the week and names the next automations", async () => {
  fromFixtures();
  await openApp("#/home");
  const glance = (id: string) => query(`[aria-labelledby="${id}"]`);
  await eventually(() => expect(glance("home-up-next").getAttribute("aria-busy")).toBe(null));
  expect(queryAll("dt, dd", glance("home-runners")).map(cell => cell.textContent)).toStrictEqual(["Busy", "1 of 3", "Not responding", "ci-runner-old"]);
  expect(queryAll("dt", glance("home-week")).map(cell => cell.textContent)).toStrictEqual(["Merged without a person", "Success rate", "Median time to merge", "Spend"]);
  expect(queryAll("dt", glance("home-up-next")).length, "the three a schedule starts soonest").toBe(3);
});

test("the composer starts a job with CreateJob and opens it, with ⌘ Enter as with its button", async () => {
  const api = fromFixtures().on(JobService.method.createJob, ({ repository }) => ({ job: job({ id: "j_new", repository }), created: true }));
  await openApp("#/home");
  await eventually(() => query("[data-composer]"));
  const start = query<HTMLButtonElement>('[data-composer] button[type="submit"]');
  expect(start.textContent, "the shortcut is shown beside the words").toMatch(/^Start job(Ctrl ↵|⌘↵)$/);
  await click(start);
  expect(document.activeElement?.id, "an empty prompt is the field to fix").toBe("home-prompt");
  expect(api.calls(JobService.method.createJob)).toStrictEqual([]);

  await setValue(query<HTMLTextAreaElement>("#home-prompt"), "Add an index on invoices.customer_id");
  await setValue(query<HTMLSelectElement>('select[aria-label="Harness"]'), "codex");
  await setValue(query<HTMLInputElement>('input[aria-label="Model"]'), "gpt-5-codex");
  await press(query("#home-prompt"), "Enter", { metaKey: true });
  await eventually(() => expect(window.location.hash).toBe("#/jobs/j_new"));
  const [started] = api.calls(JobService.method.createJob);
  expect({ ...started.wire, key: typeof started.wire.key }).toMatchObject({ key: "string", repository: "acme/api", pipeline: "default", options: { harness: "codex", model: "gpt-5-codex" }, prompt: "Add an index on invoices.customer_id" });
});

test("Save as automation sends the composer's fields with CreateAutomation, under a name it suggests", async () => {
  const api = fromFixtures().on(AutomationService.method.createAutomation, ({ name, spec }) => ({ automation: { name, spec } }));
  await openApp("#/home");
  await eventually(() => query("[data-composer]"));
  await setValue(query<HTMLTextAreaElement>("#home-prompt"), "Review open pull requests and report the ready ones");
  await click(buttonNamed("Save as automation"));
  const name = query<HTMLInputElement>("#home-automation-name");
  expect(name.value).toBe("review-open-pull-requests-and-report-the");
  await setValue(name, "pr-report");
  await click(buttonNamed("Save automation"));
  await eventually(() => expect(query('[role="status"]', query("main")).textContent).toMatch(/Saved as automation pr-report/));
  expect(api.calls(AutomationService.method.createAutomation).map(call => call.wire)).toStrictEqual([
    { name: "pr-report", spec: { repository: "acme/api", pipeline: "default", prompt: "Review open pull requests and report the ready ones" } },
  ]);
  expect(api.calls(JobService.method.createJob), "saving starts nothing").toStrictEqual([]);
});

test("a viewer's Home has no composer", async () => {
  fromFixtures("viewer");
  await openApp("#/home");
  await eventually(() => query("[data-home-line]"));
  expect(document.querySelector("[data-composer]")).toBe(null);
  expect(queryAll("button").some(button => button.textContent?.includes("Start job"))).toBe(false);
});

const heldPush = (runId: string, finding: string) => job({ id: "j_held", title: "Bump Go", state: JobState.FAILED, updatedAt: "2026-06-01T10:58:20Z", heldPush: { runId, step: "publish", findings: [finding] } });
const heldRow = () => document.querySelector('[data-inbox-push="j_held"]');
const pushDialog = () => query("[data-allow-push-dialog]");
const refusedOnHome = async (after: ReturnType<typeof job>[], reason: string) => {
  let jobs = [heldPush("run_1", "changes protected path go.mod")];
  const api = serve()
    .on(JobService.method.listJobs, () => listJobs({ jobs }))
    .on(JobService.method.rerunJob, () => {
      jobs = after;
      return connectFailure("failed_precondition", reason);
    });
  api.refuse(JobService.method.watchJobs, () => connectFailure("unavailable", "the stream is down"));
  await openApp("#/home");
  await eventually(() => expect(heldRow()).not.toBe(null));
  await click(buttonNamed("Allow this push", query('[data-inbox-push="j_held"]')));
  await click(buttonNamed("Allow and run again", pushDialog()));
  await eventually(() => query('[role="alert"]', pushDialog()));
};

test("a refused allowance keeps the dialog on Home open with the reason", async () => {
  await refusedOnHome([], "the job is still running");
  await new Promise(resolve => setTimeout(resolve, 100));
  expect(pushDialog().textContent).toMatch(/Couldn’t allow the push\. The job is still running/);
  expect(heldRow()).not.toBe(null);
});

test("with no live updates, Home shows the push of the next run when the dialog closes after a refusal", async () => {
  await refusedOnHome([heldPush("run_2", "changes protected path go.sum")], "the job ran again since you read what the push guard found; read the findings again");
  await click(buttonNamed("Cancel", pushDialog()));
  await eventually(() => expect(heldRow()?.textContent).toMatch(/go\.sum/));
  await click(buttonNamed("Allow this push", query('[data-inbox-push="j_held"]')));
  expect(pushDialog().textContent).toMatch(/go\.sum/);
  expect(pushDialog().querySelector('[role="alert"]')).toBe(null);
});
