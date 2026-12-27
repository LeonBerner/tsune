import { expect, test } from "vitest";
import React from "react";
import { JobPage, JobView } from "./page";
import { connectFailure, mockApi } from "@/testing/api";
import { active, buttonNamed, click, eventually, fakeTime, focus, isOff, pass, query, render, soon, staticHtml } from "@/testing/dom";
import { JobGroup, JobService, JobState, MergeDecision, MergeRisk, PullRequestState, RunService, RunState, UserRole, getJob, job, run, runEvents } from "@/testing/fixtures";

const now = new Date().toISOString();
const hold = "Left open: Tripwire: modifies CI workflow .github/workflows/ci.yml. https://github.com/owner/repo/pull/42";
const firstCommit = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d";
const secondCommit = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432";
const judgedRuns = (...commits: string[]) => commits.flatMap((headSha, at) => [
  run({ id: `run_${2 * at + 1}`, state: RunState.SUCCEEDED, startedAt: now, endedAt: now }),
  run({ id: `run_${2 * at + 2}`, state: RunState.SUCCEEDED, startedAt: now, endedAt: now, headSha }),
]);

const held = (init: Parameters<typeof job>[0] = {}) => getJob({
  job: job({
    id: "j_1",
    title: "Run the linter in CI",
    repository: "owner/repo",
    pipeline: "default",
    state: JobState.PR_READY,
    createdAt: now,
    updatedAt: now,
    pullRequest: { number: 42, url: "https://github.com/owner/repo/pull/42", state: PullRequestState.OPEN, stateChangedAt: now },
    mergeGate: { decision: MergeDecision.APPROVE, risk: MergeRisk.LOW, reason: "Adds one lint step." },
    ...init,
  }),
  runs: judgedRuns(firstCommit),
  hold,
});

const serve = (view = held()) => mockApi()
  .on(RunService.method.listRunEvents, () => runEvents({ events: [] }))
  .on(JobService.method.getJob, () => view);
const dialog = () => query("[data-merge-dialog]");
const mergeShown = (view: ReturnType<typeof held>, role: UserRole) => staticHtml(React.createElement(JobView, { detail: view, role })).includes("data-merge-button");

test("Merge is on a pull request the merge gate held, for whoever may run jobs", () => {
  expect(mergeShown(held(), UserRole.MEMBER)).toBe(true);
  expect(mergeShown(held(), UserRole.VIEWER), "a viewer reads only").toBe(false);
  expect(mergeShown(held({ mergeGate: undefined }), UserRole.ADMIN), "no merge gate judged it, so it merges on the forge").toBe(false);
  expect(mergeShown(held({ source: "eval" }), UserRole.ADMIN), "an eval job's pull request is never merged").toBe(false);
  expect(mergeShown(held({ pullRequest: { number: 42, waitsForChecks: true } }), UserRole.ADMIN), "Tsune merges one that waits for its checks").toBe(false);
});

test("the page of an eval job asks nobody to look at its pull request, because Tsune closes it", () => {
  const page = (init: Parameters<typeof job>[0]) => staticHtml(React.createElement(JobView, { detail: held({ mergeGate: undefined, ...init }), role: UserRole.ADMIN }));
  const asked = page({ source: "web", group: JobGroup.NEEDS_PERSON });
  expect(asked).toContain("data-merge-held");
  expect(asked).toContain("Needs you");

  const replay = page({ source: "eval", group: JobGroup.WORKING });
  expect(replay).not.toContain("data-merge-held");
  expect(replay).not.toContain("waits for a person");
  expect(replay).not.toContain("Needs you");
  expect(replay, "the pull request stays on the page").toContain("https://github.com/owner/repo/pull/42");
});

test("Merge shows why the pull request waits and the merge gate's verdict, then merges it from Tsune", async () => {
  const api = serve().on(JobService.method.mergePullRequest, () => ({ job: held().job }));
  await render(React.createElement(JobPage, { jobID: "j_1", role: UserRole.MEMBER }));
  await eventually(() => query("[data-merge-held]"));
  await click(buttonNamed("Merge", query("[data-merge-held]")));

  await eventually(() => expect(query("[data-merge-hold]", dialog()).textContent).toBe(`${hold} (opens in a new tab)`));
  expect(query("h2", dialog()).textContent).toBe("Merge pull request #42");
  expect(query<HTMLAnchorElement>("[data-merge-hold] a", dialog()).href, "its links can be followed").toBe("https://github.com/owner/repo/pull/42");
  expect(query("[data-merge-decision]", dialog()).textContent).toBe("Approved");
  expect(api.calls(JobService.method.mergePullRequest), "nothing merges before the person says so").toStrictEqual([]);

  await click(buttonNamed("Merge pull request", dialog()));
  expect(api.calls(JobService.method.mergePullRequest).map(call => [call.http, call.wire])).toStrictEqual([["POST", { jobId: "j_1", headSha: firstCommit }]]);
  await eventually(() => expect(document.querySelector("[data-merge-dialog]")).toBe(null));
});

test("a merge the forge refuses keeps the dialog open with the forge's reason", async () => {
  serve().on(JobService.method.mergePullRequest, () => connectFailure("failed_precondition", "GitHub refused to merge pull request #42: At least 1 approving review is required by reviewers with write access"));
  await render(React.createElement(JobPage, { jobID: "j_1", role: UserRole.MEMBER }));
  await eventually(() => query("[data-merge-held]"));
  await click(buttonNamed("Merge", query("[data-merge-held]")));
  await eventually(() => query("[data-merge-hold]", dialog()));
  await click(buttonNamed("Merge pull request", dialog()));

  await eventually(() => expect(query("[data-slot=error-banner]", dialog()).textContent).toMatch(/^Couldn’t merge\. GitHub refused to merge pull request #42: At least 1 approving review is required by reviewers with write access\./));
  expect(buttonNamed("Merge pull request", dialog()).disabled, "the person may try again once the forge allows it").toBe(false);
});

const refusal = "the merge gate judged another commit since you read the pull request; read it again";
const nextHold = "Left open: merge gate requires human review (high risk): Drops a column. https://github.com/owner/repo/pull/42";
const judgedAgain = () => ({ ...held({ mergeGate: { decision: MergeDecision.HUMAN_REVIEW, risk: MergeRisk.HIGH, reason: "Drops a column." } }), runs: judgedRuns(firstCommit, secondCommit), hold: nextHold });

function server() {
  fakeTime();
  let shown = held();
  let judged = firstCommit;
  let seq = 1n;
  const api = serve()
    .on(JobService.method.getJob, () => shown)
    .on(JobService.method.mergePullRequest, ({ headSha }) => headSha && headSha !== judged ? connectFailure("failed_precondition", refusal) : { job: shown.job });
  const movesOn = () => { shown = judgedAgain(); judged = secondCommit; };
  const tells = async () => {
    await soon(() => expect(api.streams(JobService.method.watchJob)).toHaveLength(1));
    const reads = api.calls(JobService.method.getJob).length;
    seq++;
    api.streams(JobService.method.watchJob)[0].push({ seq, event: { seq, type: "run.ended" } });
    await soon(() => expect(api.calls(JobService.method.getJob).length).toBeGreaterThan(reads));
    await pass(20);
  };
  return { api, movesOn, tells, streamDown: () => api.refuse(JobService.method.watchJob, () => connectFailure("unavailable", "the stream is down")) };
}

const confirm = () => buttonNamed("Merge pull request", dialog());
const shows = (commit: string) => expect(dialog().textContent).toContain(commit.slice(0, 7));
const named = (api: ReturnType<typeof serve>) => api.calls(JobService.method.mergePullRequest).map(call => call.wire.headSha);
const thePause = () => pass(2000);
const openDialog = async () => {
  await render(React.createElement(JobPage, { jobID: "j_1", role: UserRole.MEMBER }));
  await soon(() => query("[data-merge-held]"));
  await click(buttonNamed("Merge", query("[data-merge-held]")));
  await soon(() => query("[data-merge-hold]", dialog()));
};

test("the dialog shows the commit that Merge merges, which is the one that the merge gate judged last", async () => {
  const { api, movesOn } = server();
  movesOn();
  await openDialog();
  shows(secondCommit);
  expect(dialog().textContent).not.toContain(firstCommit.slice(0, 7));
  expect(isOff(confirm()), "a dialog that a person opens has no pause").toBe(false);
  await click(confirm());
  expect(named(api)).toStrictEqual([secondCommit]);
});

test("Merge in a dialog that is old names the commit that the dialog shows, and says why it was refused", async () => {
  const { api, movesOn } = server();
  await openDialog();
  shows(firstCommit);
  movesOn();
  await click(confirm());
  expect(named(api)).toStrictEqual([firstCommit]);
  await soon(() => expect(query("[data-slot=error-banner]", dialog()).textContent).toMatch(/judged another commit since you read/));
});

test("with no live updates, a refused merge brings the dialog to the new commit, and Merge counts only after a pause", async () => {
  const { api, movesOn, streamDown } = server();
  streamDown();
  await openDialog();
  movesOn();
  await click(confirm());
  await soon(() => shows(secondCommit));
  expect(query("[data-merge-hold]", dialog()).textContent).toContain("Drops a column.");
  expect(query("[data-merge-decision]", dialog()).textContent).toBe("Human review");
  expect(query("[data-slot=error-banner]", dialog()).textContent, "the person still sees why their merge did not count").toMatch(/judged another commit since you read/);
  await click(confirm());
  await pass(400);
  await click(confirm());
  expect(named(api)).toStrictEqual([firstCommit]);

  await thePause();
  await click(confirm());
  expect(named(api)).toStrictEqual([firstCommit, secondCommit]);
  await soon(() => expect(document.querySelector("[data-merge-dialog]")).toBe(null));
});

test("Merge counts only after a pause when a live update brings another commit", async () => {
  const { api, movesOn, tells } = server();
  await openDialog();
  movesOn();
  await tells();
  shows(secondCommit);
  expect(isOff(confirm())).toBe(true);
  await click(confirm());
  await pass(400);
  await click(confirm());
  expect(named(api)).toStrictEqual([]);

  await thePause();
  expect(isOff(confirm())).toBe(false);
  await click(confirm());
  expect(named(api)).toStrictEqual([secondCommit]);
});

test("a new read of the same commit brings no pause", async () => {
  const { api, tells } = server();
  await openDialog();
  await tells();
  expect(isOff(confirm())).toBe(false);
  await click(confirm());
  expect(named(api)).toStrictEqual([firstCommit]);
});

test("the focus on Merge stays in the dialog when another commit comes, and not on the button that merges", async () => {
  const { movesOn, tells } = server();
  await openDialog();
  await focus(confirm());
  movesOn();
  await tells();
  for (const wait of [async () => {}, thePause]) {
    await wait();
    expect(dialog().contains(active())).toBe(true);
    expect(active()).not.toBe(confirm());
  }
});

test("Merge is off while the dialog does not know the commit, and a person can read it again", async () => {
  const { api } = server();
  await render(React.createElement(JobPage, { jobID: "j_1", role: UserRole.MEMBER }));
  await soon(() => query("[data-merge-held]"));
  api.on(JobService.method.getJob, () => ({ ...held(), runs: [] }));
  await click(buttonNamed("Merge", query("[data-merge-held]")));
  await soon(() => buttonNamed("Retry", dialog()));
  await click(confirm());
  expect(named(api)).toStrictEqual([]);

  api.on(JobService.method.getJob, () => held());
  await click(buttonNamed("Retry", dialog()));
  await soon(() => shows(firstCommit));
  await thePause();
  await click(confirm());
  expect(named(api)).toStrictEqual([firstCommit]);
});
