/**
 * @file JobOutcome.tsx
 * @description One line on how a background job (backup run, check, restore) is going or ended: a spinner, a check or a warning icon, and the job's own words. Never colour alone.
 * Used by: the backup log dialog and the restore panel.
 */
import type { Job } from '@/api';
import { AlertTriangle, Check, Loader2 } from '@/icons/chrome';

export function JobOutcome({ job, doing, done = 'Done.' }: { job: Job | undefined; doing: string; done?: string }) {
  const status = job?.status ?? 'queued';
  const running = status === 'queued' || status === 'running';
  return (
    <div role="status" aria-live="polite" className="flex items-start gap-2 text-[13px]" data-testid="job-outcome">
      {running ? <Loader2 className="mt-0.5 h-4 w-4 flex-shrink-0 animate-spin" aria-hidden="true" /> : null}
      {status === 'succeeded' ? <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} /> : null}
      {status === 'failed' ? <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-red-ink)' }} /> : null}
      <span className="min-w-0 flex-1 text-[var(--ink)]">
        {running ? `${doing}${job?.message ? ` · ${job.message}` : '…'}` : status === 'succeeded' ? done : status === 'cancelled' ? 'Stopped.' : `Failed: ${job?.error || 'it did not finish.'}`}
      </span>
    </div>
  );
}
