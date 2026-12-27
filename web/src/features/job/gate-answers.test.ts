import { expect, test } from "vitest";
import React from "react";
import { JobPage } from "./page";
import { mockApi } from "@/testing/api";
import { buttonNamed, click, isOff, query, queryAll, render, setValue, soon } from "@/testing/dom";
import { getJob, job, JobService, JobState, pipelineStep, run, runEvents, RunService, RunState, step, StepState, UserRole, type GetJobResponse } from "@/testing/fixtures";

const reason = `The pipeline changed at step "new" since this job saved its change, and no approval of gate "new" covers that.`;
const change = { runId: "run_1", commits: [{ sha: "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d", subject: "Write the spec", files: [] }] };

const open = async (shown: GetJobResponse) => {
  const api = mockApi()
    .on(RunService.method.listRunEvents, () => runEvents())
    .on(JobService.method.getJob, () => shown)
    .on(JobService.method.getGateChange, () => change)
    .on(JobService.method.approveGate, () => ({}))
    .on(JobService.method.denyGate, () => ({}))
    .on(JobService.method.sendBackGate, () => ({}))
    .on(JobService.method.rerunJob, () => ({}));
  await render(React.createElement(JobPage, { jobID: "j_1", role: UserRole.MEMBER }));
  await soon(() => query("[data-job-page]"));
  return api;
};

const waiting = (approvalRefused: string) => getJob({
  job: job({ id: "j_1", state: JobState.WAITING, gate: { runId: "run_1", step: "g1", message: "Build this spec?", sendBackTo: "spec", approvalRefused } }),
  runs: [run({ id: "run_1", state: RunState.WAITING, hasCheckpoint: true })],
});
const gate = () => query("[data-gate]");
const showsTheChange = () => soon(() => expect(gate().textContent).toContain("Write the spec"));

test("a gate whose approval does not count says why above its buttons, and still sends the job back or ends it", async () => {
  const api = await open(waiting(reason));
  await showsTheChange();
  expect(gate().textContent).toContain(reason);
  expect(gate().textContent.indexOf(reason)).toBeLessThan(gate().textContent.lastIndexOf("Approve"));
  expect(isOff(buttonNamed("Approve", gate()))).toBe(true);
  await click(buttonNamed("Approve", gate()));
  expect(api.writes()).toStrictEqual([]);
  expect(isOff(buttonNamed("Deny", gate()))).toBe(false);
  await setValue(query<HTMLTextAreaElement>('[data-gate] textarea[aria-label="Reason"]'), "Look at it again");
  await click(buttonNamed("Send back", gate()));
  expect(api.writes()).toStrictEqual([["JobService/SendBackGate", { jobId: "j_1", message: "Look at it again", runId: "run_1" }]]);
});

test("a gate whose approval counts takes it", async () => {
  const api = await open(waiting(""));
  await showsTheChange();
  expect(isOff(buttonNamed("Approve", gate()))).toBe(false);
  await click(buttonNamed("Approve", gate()));
  expect(api.writes()).toStrictEqual([["JobService/ApproveGate", { jobId: "j_1", runId: "run_1" }]]);
});

const failed = (rerunSteps: string[], init: Parameters<typeof job>[0] = {}) => getJob({
  job: job({ id: "j_1", state: JobState.FAILED, ...init }),
  steps: ["checkout", "spec", "new", "g1", "build", "deploy"].map(name => pipelineStep({ name })),
  rerunSteps,
  runs: [run({ id: "run_1", state: RunState.FAILED, failedStep: "build", hasCheckpoint: true, steps: [
    step({ name: "checkout" }), step({ name: "spec" }), step({ name: "g1" }), step({ name: "build", state: StepState.FAILED }), step({ name: "deploy", state: StepState.SKIPPED }),
  ] })],
});
const rerunButtons = () => queryAll("[data-step-panel] button").map(button => button.textContent).filter(label => label.startsWith("Rerun from"));
const pick = (name: string) => click(query(`[data-runs] li[data-step="${name}"] > button`));

test("a failed job runs again only from the steps that the server names", async () => {
  await open(failed(["spec", "new"]));
  await soon(() => query("[data-step-panel]"));
  expect(rerunButtons(), "a gate between comes first").not.toContain("Rerun from build");
  await pick("spec");
  expect(rerunButtons()).toStrictEqual(["Rerun from spec"]);
});

test("a failed job with no step to run again from offers only a run from the first step", async () => {
  const api = await open(failed([]));
  await soon(() => query("[data-step-panel]"));
  expect(rerunButtons()).toStrictEqual([]);
  await click(buttonNamed("Run again", query("[data-job-actions]")));
  expect(api.writes()).toStrictEqual([["JobService/RerunJob", { jobId: "j_1" }]]);
});

const overBudget = { overBudget: { scope: "job", unit: "tokens", limit: 1000, spent: 1200, step: "build" } };
const raises = async (shown: GetJobResponse) => {
  const api = await open(shown);
  await soon(() => query("[data-raise-budget]"));
  await click(query("[data-raise-budget]"));
  await click(buttonNamed("Run again", query("[data-raise-budget-dialog]")));
  return api.calls(JobService.method.rerunJob).map(call => call.wire.fromStep);
};

test("a raised budget goes on at the step that went over", async () => {
  expect(await raises(failed(["spec", "g1", "build"], overBudget))).toStrictEqual(["build"]);
});

test("a raised budget goes on at the last step that keeps the change, if the step that went over is not one of them", async () => {
  expect(await raises(failed(["spec", "new"], overBudget))).toStrictEqual(["new"]);
});

test("a raised budget starts at the first step, if no step keeps the change", async () => {
  expect(await raises(failed([], overBudget))).toStrictEqual([undefined]);
});
