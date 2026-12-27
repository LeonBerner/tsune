import { useState } from "react";
import { LoaderCircle, Upload } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Code } from "@/components/ui/code";
import { Dialog, DialogClose, DialogContent, DialogTrigger } from "@/components/ui/dialog";
import { ErrorBanner } from "@/components/ui/error-banner";
import { JobService, type HeldPush, type Job } from "@/gen/tsune/v1/jobs_pb";
import { cn } from "@/components/class-names";
import { errorText, keyOf, useWrite } from "@/api/query";
import { sentence } from "@/shared/sentence";

export function Findings({ push, className }: { push: HeldPush; className?: string }) {
  return <ul data-push-findings className={cn("flex max-w-(--size-prose) list-disc flex-col gap-1 pl-5 text-pretty [overflow-wrap:anywhere] text-text-primary", className)}>
    {push.findings.map((finding, index) => <li key={index}>{finding}</li>)}
  </ul>;
}

function AllowPushDialog({ job, push, onAllowed, onRefused }: { job: Job; push: HeldPush; onAllowed: () => void; onRefused: () => void }) {
  const rerun = useWrite(JobService.method.rerunJob, { onError: onRefused });
  const failure = errorText(rerun.error);

  async function confirm() {
    if (rerun.isPending) return;
    if (await rerun.mutateAsync({ jobId: job.id, fromStep: push.step, allowHeldPush: true, runId: push.runId }).catch(() => undefined)) onAllowed();
  }

  return <DialogContent
    title="Allow this push"
    description={`The job runs again from ${push.step} and pushes the change. Its log and the audit log say that you allowed it`}
    data-allow-push-dialog
    footer={<>
      <DialogClose asChild><Button disabled={rerun.isPending}>Cancel</Button></DialogClose>
      <Button variant="primary" onClick={confirm} disabled={rerun.isPending} aria-busy={rerun.isPending || undefined}>
        {rerun.isPending ? <LoaderCircle className="motion-safe:animate-spin-running" aria-hidden="true" /> : <Upload aria-hidden="true" />}
        {rerun.isPending ? "Starting" : "Allow and run again"}
      </Button>
    </>}
  >
    <div className="flex flex-col gap-4">
      <section aria-labelledby="allow-push-why" className="flex flex-col gap-2">
        <h3 id="allow-push-why" className="text-sm font-medium text-text-secondary">Why it was held</h3>
        <Findings push={push} />
      </section>
      <p className="text-sm text-pretty text-text-secondary">A secret that reaches the forge stays in its history. Revoke it, even if a later commit takes it out.</p>
      {failure && <ErrorBanner message={`Couldn’t allow the push. ${sentence(failure)}`} />}
    </div>
  </DialogContent>;
}

export function NobodyCanAllow({ fromStep = "" }: { fromStep?: string }) {
  return <p className="max-w-(--size-prose) text-sm text-pretty text-text-secondary">
    Tsune held this push before an update, so nobody can allow it. Run the job again{fromStep && <> from <Code>{fromStep}</Code></>}, and then read what the push guard finds.
  </p>;
}

export function AllowPush({ job, push, canAllow = true, primary = false }: { job: Job; push: HeldPush; canAllow?: boolean; primary?: boolean }) {
  const client = useQueryClient();
  const [read, setRead] = useState<HeldPush>();
  const [refused, setRefused] = useState(false);

  function onRefused() {
    setRefused(true);
    void client.invalidateQueries({ queryKey: keyOf(JobService.method.getJob) });
  }

  function onOpenChange(open: boolean) {
    setRead(open ? push : undefined);
    setRefused(false);
    // Before the dialog closes, a new list could take the row on Home away, and the reason of the refusal with it.
    if (!open && refused) void client.invalidateQueries({ queryKey: keyOf(JobService.method.listJobs) });
  }

  return <Dialog open={read !== undefined} onOpenChange={onOpenChange}>
    {canAllow && push.runId && <DialogTrigger asChild>
      <Button size="sm" variant={primary ? "primary" : "secondary"} data-allow-push>
        <Upload aria-hidden="true" />Allow this push
      </Button>
    </DialogTrigger>}
    {read && <AllowPushDialog job={job} push={read} onAllowed={() => setRead(undefined)} onRefused={onRefused} />}
  </Dialog>;
}
