import { useState } from "react";
import { GitMerge, LoaderCircle, ShieldAlert, ShieldCheck } from "lucide-react";
import { StatusBadge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Code } from "@/components/ui/code";
import { Dialog, DialogClose, DialogContent, DialogTrigger } from "@/components/ui/dialog";
import { ErrorBanner } from "@/components/ui/error-banner";
import { Skeleton } from "@/components/ui/skeleton";
import { JobService, type Job } from "@/gen/tsune/v1/jobs_pb";
import { mergeGate, mergesFromTsune } from "@/shared/jobs";
import { useFocusAfterReplacement, usePauseAfterReplacement } from "@/shared/replacement";
import { shortSha } from "@/shared/short-sha";
import { errorText, useRetry, useWrite } from "@/api/query";
import { RiskBadge } from "@/components/risk-badge";
import { sentence } from "@/shared/sentence";
import { Linked } from "@/components/linked";
import { useJob } from "@/api/use-job";

export function Verdict({ job }: { job: Job }) {
  const gate = mergeGate(job);
  if (!gate?.decision && !gate?.risk) return null;
  const approved = gate.decision?.value === "approve";
  return <>
    {gate.decision && <StatusBadge data-merge-decision state={approved ? "done" : "attention"} icon={approved ? ShieldCheck : ShieldAlert}>{gate.decision.label}</StatusBadge>}
    <RiskBadge job={job} />
  </>;
}

function MergeDialog({ job, onMerged }: { job: Job; onMerged: () => void }) {
  const detail = useJob(job.id);
  const { retry, retrying } = useRetry(detail.refetch);
  const merge = useWrite(JobService.method.mergePullRequest, { onError: () => { void detail.refetch(); } });
  const shown = detail.data?.job ?? job;
  const commit = mergesFromTsune(detail.data?.job) ? detail.data?.runs.findLast(run => run.headSha)?.headSha ?? "" : "";
  const [lastCommit, setLastCommit] = useState(commit);
  if (commit && commit !== lastCommit) setLastCommit(commit);
  const paused = usePauseAfterReplacement(lastCommit ? [lastCommit] : []);
  const dialog = useFocusAfterReplacement<HTMLDivElement>(lastCommit);
  const off = !commit || paused || merge.isPending;
  const number = job.pullRequest?.number;
  const hold = detail.data?.hold || shown.mergeGate?.reason || "";
  const failure = errorText(merge.error);
  const unread = errorText(detail.error);

  async function confirm() {
    if (off) return;
    if (await merge.mutateAsync({ jobId: job.id, headSha: commit }).catch(() => undefined)) onMerged();
  }

  return <DialogContent
    title={`Merge pull request #${number}`}
    description="Tsune merges it with its own token, and notes on the pull request that you merged it"
    data-merge-dialog
    {...dialog}
    footer={<>
      <DialogClose asChild><Button disabled={merge.isPending}>Cancel</Button></DialogClose>
      <div data-decides className="contents">
        <Button variant="primary" onClick={confirm} disabled={detail.isPending} aria-disabled={off || undefined} aria-busy={merge.isPending || undefined}>
          {merge.isPending ? <LoaderCircle className="motion-safe:animate-spin-running" aria-hidden="true" /> : <GitMerge aria-hidden="true" />}
          {merge.isPending ? "Merging" : "Merge pull request"}
        </Button>
      </div>
    </>}
  >
    <div className="flex flex-col gap-4">
      {(detail.isPending || hold || commit) && <section aria-labelledby="merge-why" className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <h3 id="merge-why" className="text-sm font-medium text-text-secondary">Why it waits</h3>
          <Verdict job={shown} />
        </div>
        {detail.isPending
          ? <Skeleton className="max-w-96" />
          : hold && <p data-merge-hold className="max-w-(--size-prose) text-pretty break-words"><Linked text={hold} /></p>}
        {commit && <p className="text-sm text-text-secondary">Merges commit <Code title={commit}>{shortSha(commit)}</Code>, which the merge gate judged last</p>}
      </section>}
      <p className="text-sm text-pretty text-text-secondary">The forge’s rules still apply. A required review or a failing check refuses the merge, and the pull request stays held.</p>
      {!detail.isPending && !commit && <ErrorBanner message={unread ? `Couldn’t read the job. ${sentence(unread)}` : "Tsune can’t tell which commit the merge gate judged last, so it can’t merge yet. Read the job again."} onRetry={retry} retrying={retrying} />}
      {failure && <ErrorBanner message={`Couldn’t merge. ${sentence(failure)}`} />}
    </div>
  </DialogContent>;
}

export function MergeButton({ job, primary = false }: { job: Job; primary?: boolean }) {
  const [open, setOpen] = useState(false);
  return <Dialog open={open} onOpenChange={setOpen}>
    <DialogTrigger asChild>
      <Button size="sm" variant={primary ? "primary" : "secondary"} data-merge-button>
        <GitMerge aria-hidden="true" />Merge
      </Button>
    </DialogTrigger>
    {open && <MergeDialog job={job} onMerged={() => setOpen(false)} />}
  </Dialog>;
}
