/**
 * @file JobPanel.tsx
 * @description The side panel of one backup: its state in words, what it covers, where it goes and how each destination did last, when it runs, what it keeps and how many restore points there are, with Run now (Stop while it runs), Log, Restore, Change, Pause or Resume and Delete. Deleting asks for the backup's name and says the stored restore points stay. Above them, the backup’s restore points as layers.
 * Used by: the Backups page, through the shell's side panel slot.
 */
import { useState } from 'react';
import type { BackupJob, Destination } from '@/api';
import { Clock, Database, Folder, HardDrive, Pause, Play, RotateCcw, Square } from '@/icons/chrome';
import { changedText, destinationsText, healthStatus, problemText, reportedRun, restorePointsOf, retentionText, scheduleText, sourcesText } from '@/lib/backupText';
import { formatDateTime } from '@/lib/format';
import { LayersPicture } from '@/pictures/backups';
import { useBackupsStore } from '@/stores/backupsStore';
import { CORAL_BUTTON, DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';
import { DeleteJobDialog } from './DeleteJobDialog';
import { draftOf, inputOf } from './jobForm';

interface Props {
  job: BackupJob;
  destinations: readonly Destination[];
  appNames: Record<string, string>;
  running: boolean;
  onRun: () => void;
  /** Stops the run in progress. */
  onStop: () => void;
  onLog: () => void;
  onRestore: () => void;
  onEdit: () => void;
  /** The backup is gone: close the panel. */
  onGone: () => void;
}

export function JobPanel({ job, destinations, appNames, running, onRun, onStop, onLog, onRestore, onEdit, onGone }: Props) {
  const [deleting, setDeleting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = reportedRun(job);
  const health = job.status.running || running ? 'running' : job.status.status;
  const problem = problemText(run, health === 'running' ? 'succeeded' : health);
  const points = restorePointsOf(job);
  const changed = changedText(run);

  const toggle = async () => {
    setError(await useBackupsStore.getState().saveJob(inputOf({ ...draftOf(job), enabled: !job.enabled }), job.id));
  };

  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="job-panel">
      <div className="flex flex-col gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <StatusChip status={healthStatus(health)} />
          {job.enabled ? null : <span className="text-[12.5px] text-[var(--ink-2)]">Paused: it does not run until you resume it.</span>}
        </div>
        {problem ? (
          <p className="text-[13px] font-medium" style={{ color: health === 'failed' || health === 'warning' ? 'var(--hue-red-ink)' : 'var(--ink-2)' }}>
            {problem}
          </p>
        ) : null}
      </div>

      <LayersPicture job={job} running={running} className="mx-auto h-[150px] w-[200px] max-w-full" />

      <PanelSection title="What it backs up">
        <Property icon={Folder} label="Covers">
          {sourcesText(job.sources, appNames)}
        </Property>
        <Property icon={HardDrive} label="Goes to">
          {destinationsText(job, destinations)}
        </Property>
      </PanelSection>

      <PanelSection title="When">
        <Property icon={Clock} label="Runs">
          {scheduleText(job.schedule)}
        </Property>
        {job.enabled && job.status.nextRun ? (
          <Property icon={Clock} label="Next run">
            {formatDateTime(job.status.nextRun)}
          </Property>
        ) : null}
        {run ? (
          <Property icon={Clock} label="Last run">
            {formatDateTime(run.startedAt)}
            {changed ? <span className="text-[var(--ink-2)]"> · {changed}</span> : null}
          </Property>
        ) : (
          <PanelNote>It has not run yet.</PanelNote>
        )}
        <Property icon={Database} label="Keeps">
          {retentionText(job).replace('keeps ', '')}
        </Property>
        <Property icon={Database} label="Restore points">
          {points}
        </Property>
      </PanelSection>

      {job.status.destinations.length > 0 ? (
        <PanelSection title="Each destination">
          {job.status.destinations.map((d) => (
            <Property key={d.destination} icon={HardDrive} label={d.name}>
              <StatusChip status={healthStatus(d.waiting ? 'waiting' : (d.last?.status ?? 'never'))} />
              {d.lastSuccess ? <span className="text-xs text-[var(--ink-2)]">last good {formatDateTime(d.lastSuccess.finishedAt)}</span> : null}
            </Property>
          ))}
        </PanelSection>
      ) : null}

      <ErrorLine message={error} />
      <div className="flex flex-wrap gap-2">
        {health === 'running' && job.status.jobId ? (
          <button type="button" className={CORAL_BUTTON} onClick={onStop}>
            <Square className="h-4 w-4" aria-hidden="true" />
            Stop
          </button>
        ) : (
          <button type="button" className={CORAL_BUTTON} onClick={onRun} disabled={health === 'running'}>
            {health === 'failed' || health === 'warning' ? <RotateCcw className="h-4 w-4" aria-hidden="true" /> : <Play className="h-4 w-4" aria-hidden="true" />}
            {health === 'running' ? 'Running…' : health === 'failed' || health === 'warning' ? 'Retry now' : 'Run now'}
          </button>
        )}
        <button type="button" className={OUTLINE_BUTTON} onClick={onRestore}>
          Restore
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={onLog}>
          Log
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={onEdit}>
          Change
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={() => void toggle()}>
          {job.enabled ? <Pause className="h-4 w-4" aria-hidden="true" /> : <Play className="h-4 w-4" aria-hidden="true" />}
          {job.enabled ? 'Pause' : 'Resume'}
        </button>
      </div>
      {job.system ? (
        <PanelNote>This is Yard’s own settings backup. It can be paused or changed, but not deleted.</PanelNote>
      ) : (
        <div>
          <button type="button" className={DANGER_BUTTON} onClick={() => setDeleting(true)}>
            Delete backup
          </button>
        </div>
      )}
      {deleting ? <DeleteJobDialog job={job} onClose={() => setDeleting(false)} onDeleted={onGone} /> : null}
    </div>
  );
}
