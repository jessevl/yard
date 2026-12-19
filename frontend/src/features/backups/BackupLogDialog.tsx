/**
 * @file BackupLogDialog.tsx
 * @description The log of a backup run, check or restore: the job's outcome in words and its log lines, followed live while it runs, with Stop while a backup run is going. Given a backup it also lists that backup's recent runs, so an earlier failure can be opened.
 * Used by: the Backups page (Log, Run now, Check now, restores).
 */
import { useEffect, useState } from 'react';
import type { BackupJob } from '@/api';
import { Square } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { plainLog, useJob } from '@/lib/useJob';
import { useBackupsStore } from '@/stores/backupsStore';

import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { SelectField } from '@/ui/fields';
import { healthStatus } from '@/lib/backupText';
import { JobOutcome } from './JobOutcome';

interface Props {
  title: string;
  /** The job record to follow. */
  jobId?: string | null;
  /** Lists the runs of this backup and follows the chosen one. */
  backup?: BackupJob;
  doing?: string;
  onClose: () => void;
}

export function BackupLogDialog({ title, jobId = null, backup, doing = 'Working', onClose }: Props) {
  const runs = useBackupsStore((s) => (backup ? s.runs[backup.id] : undefined));
  const [chosen, setChosen] = useState<string | null>(null);
  useEffect(() => {
    if (backup) void useBackupsStore.getState().loadRuns(backup.id);
  }, [backup]);

  const selected = chosen ?? jobId ?? runs?.[0]?.jobId ?? null;
  const { job, lines } = useJob(selected, { log: true });
  const [stopping, setStopping] = useState(false);
  // Only a backup run is offered a stop: halting a restore half way would leave the place half restored.
  const stoppable = job?.kind === 'backup.run' && (job.status === 'queued' || job.status === 'running');
  const stop = async () => {
    if (!job) return;
    setStopping(true);
    await useBackupsStore.getState().stopRun(job.id);
    setStopping(false);
  };

  return (
    <Dialog
      title={title}
      onClose={onClose}
      size="2xl"
      footer={
        <>
          {stoppable ? (
            <button type="button" className={OUTLINE_BUTTON} onClick={() => void stop()} disabled={stopping}>
              <Square className="h-4 w-4" aria-hidden="true" />
              {stopping ? 'Stopping…' : 'Stop'}
            </button>
          ) : null}
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
            Close
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {backup && runs && runs.length > 0 ? (
          <SelectField label="Run" value={selected ?? ''} onChange={(e) => setChosen(e.target.value)}>
            {runs.map((run) => (
              <option key={run.id} value={run.jobId}>
                {formatDateTime(run.startedAt)} · {healthStatus(run.status).label} · {run.destination ? (backup.status.destinations.find((d) => d.destination === run.destination)?.name ?? 'destination') : ''}
              </option>
            ))}
          </SelectField>
        ) : null}
        {backup && runs && runs.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">This backup has not run yet.</p> : null}
        {selected ? (
          <>
            <JobOutcome job={job} doing={doing} />
            <pre aria-label="Log" tabIndex={0} className="max-h-[50vh] min-h-24 overflow-auto whitespace-pre-wrap break-words rounded-[var(--radius-tree)] border border-[var(--line)] bg-[var(--paper-2)] p-3 font-mono text-[12px] leading-5 text-[var(--ink)]">
              {lines.length > 0 ? plainLog(lines).join('\n') : 'No log lines yet.'}
            </pre>
          </>
        ) : null}
      </div>
    </Dialog>
  );
}
