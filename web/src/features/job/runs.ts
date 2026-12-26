import { HistoryKind, RunState, StepState, type HistoryEntry, type PipelineStep, type Run } from "@/gen/tsune/v1/jobs_pb";
import type { JobStateName } from "@/shared/jobs";
import type { RunView, StepStateName } from "@/shared/step-log";

export type StepTab = "log" | "transcript" | "changes" | "route";

export type Selection = { runId: string; step: string; tab: StepTab };

export type Choice = { tab: StepTab; step?: { runId: string; name: string; latestRunId: string } };

export const firstChoice: Choice = { tab: "log" };

const looksFirst = new Set<StepStateName>(["running", "waiting", "held", "failed", "timed_out", "denied"]);

export function focusStep(view: RunView): string {
  const steps = view.steps;
  return (steps.find(step => looksFirst.has(step.state))
    ?? steps.findLast(step => step.state !== "pending" && step.state !== "skipped")
    ?? steps[0])?.name ?? "";
}

export function selectionOf(choice: Choice, views: RunView[]): Selection | null {
  const latest = views.at(-1);
  if (!latest) return null;
  const picked = choice.step;
  const view = picked && picked.latestRunId === latest.run.id ? views.find(each => each.run.id === picked.runId) : undefined;
  if (!picked || !view) return { runId: latest.run.id, step: focusStep(latest), tab: choice.tab };
  const step = view.steps.some(each => each.name === picked.name) ? picked.name : focusStep(view);
  return { runId: view.run.id, step, tab: choice.tab };
}

export function pickStep(choice: Choice, views: RunView[], runId: string, name?: string): Choice {
  const view = views.find(each => each.run.id === runId);
  const latest = views.at(-1);
  if (!view || !latest) return choice;
  return { ...choice, step: { runId, name: name ?? focusStep(view), latestRunId: latest.run.id } };
}

export function pickTab(choice: Choice, tab: StepTab): Choice {
  return { ...choice, tab };
}

export type RunEntry = { view: RunView; open: boolean };

export function runsColumn(views: RunView[], selection: Selection | null): RunEntry[] {
  const latest = views.at(-1)?.run.id;
  return views.map(view => ({ view, open: view.run.id === latest || view.run.id === selection?.runId })).reverse();
}

export function repliesByRun(history: HistoryEntry[]): Map<string, HistoryEntry[]> {
  const replies = new Map<string, HistoryEntry[]>();
  for (const entry of history) {
    if (entry.kind !== HistoryKind.COMMENT) continue;
    replies.set(entry.consumedByRun, [...replies.get(entry.consumedByRun) ?? [], entry]);
  }
  return replies;
}

export function runLabel({ mergeGate, number }: RunView): string {
  return mergeGate ? "Merge gate run" : `Run ${number}`;
}

// Tsune checks only the change that the gate shows, and never the patch that a step wrote.
export function offersPatch({ run, outcome }: RunView): boolean {
  return run.hasPatch && outcome !== "waiting";
}

export type Ending = { words: string; step?: string };

export function runEnding({ run, outcome, gate }: RunView): Ending {
  const at = (words: string, step: string): Ending => step ? { words: `${words} at`, step } : { words };
  switch (outcome) {
    case "succeeded": return { words: "Succeeded" };
    case "failed": return at("Failed", run.failedStep);
    case "timed_out": return at("Timed out", gate || run.failedStep);
    case "approved": return at("Approved", gate);
    case "denied": return at("Denied", gate);
    case "sent_back": return at("Sent back", gate);
    case "waiting": return at("Waiting", gate);
    case "cancelled": return { words: "Cancelled" };
    case "interrupted": return { words: "Its runner went away" };
    case "running": return { words: "Running" };
    case "queued": return { words: "Queued" };
    default: return { words: "" };
  }
}

// RerunJob carries on in the workspace of the same run. A run that waits at a gate offers only its own.
export function savedRun(runs: Run[]): Run | undefined {
  const latest = runs.at(-1);
  if (!latest || latest.hasCheckpoint || !latest.resumeFromStep || latest.state === RunState.WAITING) return latest;
  return runs.findLast(run => run.hasCheckpoint);
}

const stoppedAt = new Set([StepState.FAILED, StepState.TIMED_OUT, StepState.WAITING]);

// RerunJob refuses any step but these.
export function resumableSteps(state: JobStateName, saved: Run | undefined, planned: PipelineStep[] = []): string[] {
  if (state !== "failed" || !saved?.hasCheckpoint) return [];
  const failed = saved.failedStep || saved.steps.find(step => stoppedAt.has(step.state))?.name || "";
  const order = (planned.length ? planned : saved.steps).map(step => step.name);
  const end = order.indexOf(failed);
  if (end < 0) return [];
  return order.slice(Math.max(1, order.indexOf("checkout") + 1), end + 1);
}

// The latest run may show none of the steps that it can carry on from, so it offers the last of them.
export function rerunStep(runs: Run[], resumable: string[], runId: string, step: string): string {
  const latest = runs.at(-1)?.id;
  const saved = savedRun(runs)?.id;
  if (runId !== latest && runId !== saved) return "";
  if (resumable.includes(step)) return step;
  return runId !== saved ? resumable.at(-1) ?? "" : "";
}
