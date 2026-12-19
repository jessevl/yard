/**
 * @file HostJobDialog.tsx
 * @description The live log of one host job (check, install, restart, shut down, Docker update or Yard's own update): the outcome in words (spinner, check or warning, never colour alone) and the streamed log lines. For a restart and a Docker update it says that Yard may go away and that the page reconnects by itself.
 * Used by: the Host updates page and its Yard tile.
 */
import { useState } from 'react';
import { AlertTriangle, Check, Loader2 } from '@/icons/chrome';
import { plainLog, useJob } from '@/lib/useJob';
import type { HostRun } from '@/stores/hostUpdatesStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';

/** What the dialog follows: a host update job, a power action or Yard's own update. */
export interface DialogRun {
  kind: HostRun['kind'] | 'shutdown' | 'yard';
  jobId: string;
}

const TEXT: Record<DialogRun['kind'], { title: string; doing: string; done: string; doneTitle?: string; note?: string }> = {
  check: { title: 'Checking for updates', doing: 'Checking', done: 'Checked.', doneTitle: 'Checked for updates' },
  install: { title: 'Installing updates', doing: 'Installing', done: 'The updates are installed.', doneTitle: 'Updates installed' },
  restart: {
    title: 'Restarting the server',
    doing: 'Stopping the apps and restarting',
    done: 'The restart was requested. This server goes down now.',
    note: 'Yard is unreachable while the server restarts. Apps that were running start again once it is back, and this page reconnects by itself.',
  },
  shutdown: {
    title: 'Shutting the server down',
    doing: 'Stopping the apps and shutting down',
    done: 'The shut down was requested. This server powers off now.',
    note: 'Yard is unreachable until you switch the server on again. Apps that were running start again at the next start.',
  },
  yard: {
    title: 'Updating Yard',
    doing: 'Updating Yard',
    done: 'The update job finished.',
    note: 'Yard is replaced by the new version and unreachable for a moment. If the new version does not start, the old one comes back. This page reconnects by itself.',
  },
  docker: {
    title: 'Updating Docker',
    doing: 'Updating Docker',
    done: 'Docker is updated.',
    note: 'Docker restarting stops Yard for a moment. Yard carries on from where it was and this page reconnects by itself.',
  },
};

/** Kinds whose job message is a tool's own words ("apt"), not for people: those show plain steps and keep the log behind Show details. */
const PLAIN: ReadonlySet<DialogRun['kind']> = new Set(['check', 'install']);

export function HostJobDialog({ run, offline, restartNeeded = false, onClose }: { run: DialogRun; offline: boolean; restartNeeded?: boolean; onClose: () => void }) {
  const [details, setDetails] = useState(false);
  const { job, lines } = useJob(run.jobId, { log: true });
  const text = TEXT[run.kind];
  const status = job?.status ?? 'queued';
  const running = status === 'queued' || status === 'running';
  const plain = PLAIN.has(run.kind);
  const finished = status === 'succeeded';
  const title = finished && text.doneTitle ? (run.kind === 'install' && restartNeeded ? 'Restart needed' : text.doneTitle) : text.title;
  const done = run.kind === 'install' && restartNeeded ? 'The updates are installed. The server needs a restart for some of them.' : text.done;

  return (
    <Dialog
      title={title}
      onClose={onClose}
      size="2xl"
      footer={
        <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
          {running ? 'Hide' : finished && text.doneTitle ? 'Done' : 'Close'}
        </button>
      }
    >
      <div className="flex flex-col gap-3">
        <div role="status" aria-live="polite" className="flex items-start gap-2 text-[13px]" data-testid="host-job-outcome">
          {running ? <Loader2 className="mt-0.5 h-4 w-4 flex-shrink-0 animate-spin" aria-hidden="true" /> : null}
          {status === 'succeeded' ? <Check className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} /> : null}
          {status === 'failed' || status === 'cancelled' ? <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-red-ink)' }} /> : null}
          <span className="min-w-0 flex-1 text-[var(--ink)]">
            {offline ? 'Yard is not answering. Waiting for it to come back…' : running ? `${text.doing}${job?.message && !plain ? ` · ${job.message}` : '…'}` : finished ? done : status === 'cancelled' ? 'Cancelled.' : `Failed: ${job?.error || 'it did not finish.'}`}
          </span>
        </div>
        {text.note ? <p className="text-[12.5px] text-[var(--ink-2)]">{text.note}</p> : null}
        {plain ? (
          <button type="button" className="self-start text-[12.5px] font-medium text-[var(--ink-2)] underline-offset-2 hover:underline" aria-expanded={details} onClick={() => setDetails((d) => !d)}>
            {details ? 'Hide details' : 'Show details'}
          </button>
        ) : null}
        {!plain || details ? (
        <pre aria-label="Log" tabIndex={0} className="max-h-[50vh] min-h-24 overflow-auto whitespace-pre-wrap break-words rounded-[var(--radius-tree)] border border-[var(--line)] bg-[var(--paper-2)] p-3 font-mono text-[12px] leading-5 text-[var(--ink)]">
          {lines.length > 0 ? plainLog(lines).join('\n') : 'No log lines yet.'}
        </pre>
        ) : null}
      </div>
    </Dialog>
  );
}
