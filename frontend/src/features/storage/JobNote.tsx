/**
 * @file JobNote.tsx
 * @description A short live account of one disk job: a spinner, a check or a warning with a word, and the error when it failed. Never colour alone.
 * Used by: the setup dialog.
 */
import type { Job } from '@/api';
import { AlertTriangle, Check, Loader2 } from '@/icons/chrome';

export function JobNote({ job, doing }: { job: Job | undefined; doing: string }) {
  const status = job?.status ?? 'queued';
  const running = status === 'queued' || status === 'running';
  return (
    <div role="status" aria-live="polite" className="flex items-start gap-2 text-[13px]" data-testid="job-note">
      {running ? <Loader2 className="mt-0.5 h-4 w-4 flex-shrink-0 animate-spin" aria-hidden="true" /> : null}
      {status === 'succeeded' ? <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} /> : null}
      {status === 'failed' || status === 'cancelled' ? <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-red-ink)' }} /> : null}
      <span className="min-w-0 flex-1 text-[var(--ink)]">
        {running ? `${doing}${job?.message ? ` · ${job.message}` : '…'}` : status === 'succeeded' ? 'Done.' : status === 'cancelled' ? 'Cancelled.' : `Failed: ${job?.error || 'the job did not finish.'}`}
      </span>
    </div>
  );
}
