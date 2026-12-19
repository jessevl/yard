/**
 * @file JobSummary.tsx
 * @description A short, live account of one job for dialogs and notices: the step in words, a spinner or a result icon (never colour alone), and the job's error when it failed. The full log view is DeployProgress; this is for work that is over in seconds (remove, start, stop).
 * Used by: the remove dialog and the app action notice.
 */
import { AlertTriangle, Check, Loader2 } from '@/icons/chrome';
import type { Job } from '@/api';

export function JobSummary({ job, doing, done = 'Done.' }: { job: Job | undefined; doing: string; /** What a finished job says; plain "Done." when nothing more is known. */ done?: string }) {
  const status = job?.status ?? 'queued';
  const running = status === 'queued' || status === 'running';
  return (
    <div role="status" aria-live="polite" className="flex items-start gap-2 text-[13px]" data-testid="job-summary">
      {running ? <Loader2 className="mt-0.5 h-4 w-4 flex-shrink-0 animate-spin" aria-hidden="true" /> : null}
      {status === 'succeeded' ? <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} /> : null}
      {status === 'failed' || status === 'cancelled' ? <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-red-ink)' }} /> : null}
      <span className="min-w-0 flex-1 text-[var(--ink)]">
        {running ? `${doing}${job?.message ? ` · ${job.message}` : '…'}` : status === 'succeeded' ? done : status === 'cancelled' ? 'Cancelled.' : `Failed: ${job?.error || 'the job did not finish.'}`}
      </span>
    </div>
  );
}
