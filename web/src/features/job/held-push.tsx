import { Code } from "@/components/ui/code";
import { PanelSection } from "@/components/ui/panel";
import { StatusIcon } from "@/components/ui/status-icon";
import type { HeldPush, Job } from "@/gen/tsune/v1/jobs_pb";
import { AllowPush, Findings, NobodyCanAllow } from "@/components/job/allow-push";

export function HeldPushPanel({ job, push, canRun, canRerunFromStep, hasChange }: { job: Job; push: HeldPush; canRun: boolean; canRerunFromStep: boolean; hasChange: boolean }) {
  const canAllow = canRun && canRerunFromStep && hasChange && Boolean(push.runId);
  return <section data-push-held aria-labelledby="push-held" className="min-w-0 rounded-container border border-(--status-attention) bg-background-surface shadow-(--shadow-low)">
    <header className="flex min-h-(--size-row-default) flex-wrap items-center gap-2 border-b border-border-subtle bg-(--status-attention-tint) px-4 py-2">
      <StatusIcon state="attention" />
      <h2 id="push-held" className="text-md font-medium text-(--status-attention-fg)">Push held</h2>
    </header>
    <PanelSection>
      <p className="max-w-(--size-prose) text-base text-pretty text-text-primary">Nothing was pushed. <Code>{push.step}</Code> stopped because the change:</p>
      <Findings push={push} className="text-base" />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 empty:hidden">
        <AllowPush job={job} push={push} canAllow={canAllow} primary />
        {canRun && !push.runId && <NobodyCanAllow fromStep={canRerunFromStep ? push.step : ""} />}
        {canRun && push.runId && !canAllow && <p data-push-refused className="max-w-(--size-prose) text-sm text-pretty text-text-secondary">
          {hasChange
            ? <>Nobody can allow this push now, because <Code>{push.step}</Code> is no longer in the pipeline, or a gate before it has no approval for this change.</>
            : "Nobody can allow this push, because its run did not save the change."}
        </p>}
        {canAllow && <p className="text-sm text-pretty text-text-secondary">Or reply with what to change, and the job runs again</p>}
      </div>
    </PanelSection>
  </section>;
}
