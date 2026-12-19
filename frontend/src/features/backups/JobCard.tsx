/**
 * @file JobCard.tsx
 * @description One backup as a card: its name, the schedule, what it keeps and its restore points, an overall status word, one primary action (Stop while it runs, Retry when something failed, else Run now) and the "…" menu; the From → To body (JobFlow); and a footer with Restore, Log, Change and the next run. Clicking the card's empty parts opens the backup's side panel, as the name does.
 * Used by: the Backups page.
 */
import type { MouseEvent } from 'react';
import type { App, BackupJob, Destination, StorageMap } from '@/api';
import { Loader2, Play, RotateCcw, Square } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { RowMenu } from '@/ui/RowMenu';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { restorePointsOf, retentionText, scheduleText } from '@/lib/backupText';
import { overallWord } from './backupViews';
import { JobFlow } from './JobFlow';

interface Props {
  job: BackupJob;
  destinations: readonly Destination[];
  apps: readonly App[];
  appNames: Record<string, string>;
  map: StorageMap | null;
  running: boolean;
  selected?: boolean;
  /** Opens the backup's side panel. */
  onOpen: () => void;
  onRun: () => void;
  /** Stops the run in progress. */
  onStop: () => void;
  /** Runs the backup again for one destination only. */
  onRetry: (destination: string, name: string) => void;
  onLog: () => void;
  onRestore: () => void;
  onEdit: () => void;
  onToggle: () => void;
  onDelete: () => void;
}

const INTERACTIVE = 'button, a, input, select, textarea, [role="menu"]';
const TEXT_BUTTON =
  'inline-flex h-8 items-center rounded-full px-3 text-[13px] font-medium text-[var(--ink)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

export function JobCard({ job, destinations, apps, appNames, map, running, selected = false, onOpen, onRun, onStop, onRetry, onLog, onRestore, onEdit, onToggle, onDelete }: Props) {
  const overall = overallWord(job, running);
  const busy = overall.label === 'Running';
  // A run can be stopped once the server names it; a run just started from this page has no id for a moment.
  const stoppable = busy && Boolean(job.status.jobId);
  const failing = job.status.destinations.some((d) => d.last?.status === 'failed' || d.last?.status === 'warning') || job.status.status === 'failed' || job.status.status === 'warning';
  const points = restorePointsOf(job);

  const click = (event: MouseEvent) => {
    if (event.target instanceof Element && event.target.closest(INTERACTIVE)) return;
    onOpen();
  };

  return (
    <li
      className={`overflow-hidden rounded-[var(--radius-list)] border bg-[var(--paper)] ${selected ? 'border-[var(--coral-line)] ring-1 ring-[var(--coral-line)]' : 'border-[var(--line)]'}`}
      aria-current={selected ? true : undefined}
      data-testid={`job-${job.id}`}
      onClick={click}
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-4">
        <div className="min-w-0 flex-[1_1_260px]">
          <h3 className="text-[16px] font-[650] tracking-[-0.01em] text-[var(--ink)]">
            <button type="button" onClick={onOpen} className="rounded-sm text-left hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
              {job.name}
            </button>
            {job.enabled ? null : <span className="ml-2 text-[12.5px] font-normal text-[var(--ink-2)]">Paused</span>}
          </h3>
          <p className="text-[12.5px] text-[var(--ink-2)]">
            {scheduleText(job.schedule)} · {retentionText(job)} · {points} {points === 1 ? 'restore point' : 'restore points'}
          </p>
        </div>
        <StatusWord tone={overall.tone}>{overall.label}</StatusWord>
        {stoppable ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={onStop} aria-label={`Stop ${job.name}`}>
            <Square className="h-4 w-4" aria-hidden="true" />
            Stop
          </button>
        ) : (
          <button type="button" className={OUTLINE_BUTTON} onClick={onRun} disabled={busy} aria-label={`${failing ? 'Try again: run' : 'Run'} ${job.name} now`}>
            {busy ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : failing ? <RotateCcw className="h-4 w-4" aria-hidden="true" /> : <Play className="h-4 w-4" aria-hidden="true" />}
            {failing ? 'Retry' : 'Run now'}
          </button>
        )}
        <RowMenu
          label={`${job.name} actions`}
          items={[
            { label: 'Open', onSelect: onOpen },
            stoppable ? { label: 'Stop', onSelect: onStop } : { label: 'Run now', onSelect: onRun, disabled: busy },
            { label: 'Restore…', onSelect: onRestore },
            { label: 'Log', onSelect: onLog },
            { label: 'Change', onSelect: onEdit },
            { label: job.enabled ? 'Pause' : 'Resume', onSelect: onToggle },
            { label: 'Delete…', danger: true, onSelect: onDelete, disabled: job.system },
          ]}
        />
      </div>
      <JobFlow job={job} destinations={destinations} apps={apps} appNames={appNames} map={map} onRetry={onRetry} />
      <div className="flex flex-wrap items-center gap-1 border-t border-[var(--line)] px-4 py-2.5">
        <button type="button" className={`${TEXT_BUTTON} bg-[var(--paper-3)]`} onClick={onRestore} aria-label={`Restore from ${job.name}`}>
          Restore
        </button>
        <button type="button" className={TEXT_BUTTON} onClick={onLog} aria-label={`Log of ${job.name}`}>
          Log
        </button>
        <button type="button" className={TEXT_BUTTON} onClick={onEdit} aria-label={`Change ${job.name}`}>
          Change
        </button>
        <span className="flex-1" />
        {job.enabled && job.status.nextRun ? <span className="px-2 text-[12.5px] tabular-nums text-[var(--ink-2)]">Next {formatDateTime(job.status.nextRun)}</span> : null}
      </div>
    </li>
  );
}
