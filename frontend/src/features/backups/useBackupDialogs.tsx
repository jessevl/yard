/**
 * @file useBackupDialogs.tsx
 * @description The dialogs and the actions that open them, shared by every Backups page (Backups, Restore, History, Destinations): run now and retry (they follow the run in the log dialog), the log of a backup, the backup and destination editors, and the integrity check. One hook so each page does not rebuild the same state; the page renders `dialogs` once.
 * Used by: the Backups pages.
 */
import { useState, type ReactNode } from 'react';
import type { BackupJob, Destination } from '@/api';
import { useBackupsStore } from '@/stores/backupsStore';
import { BackupLogDialog } from './BackupLogDialog';
import { DestinationDialog } from './DestinationDialog';
import { JobEditor } from './JobEditor';

type Dialog =
  | { kind: 'job'; job?: BackupJob; preset?: { apps: string[]; folders: string[] } }
  | { kind: 'destination'; destination?: Destination }
  | { kind: 'log'; title: string; jobId?: string; backup?: BackupJob; doing: string }
  | null;

export interface BackupDialogs {
  /** Render this once in the page. */
  dialogs: ReactNode;
  /** The backups started from this page, so their rows say Running at once. */
  started: readonly string[];
  newJob: (preset?: { apps: string[]; folders: string[] }) => void;
  editJob: (job: BackupJob) => void;
  newDestination: () => void;
  editDestination: (destination: Destination) => void;
  run: (job: BackupJob) => Promise<void>;
  /** Runs the backup again for one destination only. */
  retry: (job: BackupJob, destination: string, name: string) => Promise<void>;
  log: (job: BackupJob) => void;
  /** Opens the log of a run that already finished (its job record). */
  runLog: (title: string, jobId: string) => void;
  check: (destination: Destination) => Promise<void>;
}

export function useBackupDialogs(destinations: readonly Destination[]): BackupDialogs {
  const [dialog, setDialog] = useState<Dialog>(null);
  const [started, setStarted] = useState<string[]>([]);

  const closeDialog = () => {
    setDialog(null);
    setStarted([]);
    void useBackupsStore.getState().load();
  };

  const follow = async (job: BackupJob, jobId: string | null, title: string) => {
    if (!jobId) return;
    setStarted((s) => [...s, job.id]);
    setDialog({ kind: 'log', title, jobId, doing: 'Backing up' });
  };

  return {
    started,
    newJob: (preset) => setDialog({ kind: 'job', preset }),
    editJob: (job) => setDialog({ kind: 'job', job }),
    newDestination: () => setDialog({ kind: 'destination' }),
    editDestination: (destination) => setDialog({ kind: 'destination', destination }),
    run: async (job) => follow(job, await useBackupsStore.getState().runNow(job.id), `Running ${job.name}`),
    retry: async (job, destination, name) => follow(job, await useBackupsStore.getState().runNow(job.id, [destination]), `Retrying ${job.name} for ${name}`),
    log: (job) => setDialog({ kind: 'log', title: `Log of ${job.name}`, backup: job, doing: 'Backing up' }),
    runLog: (title, jobId) => setDialog({ kind: 'log', title, jobId, doing: 'Backing up' }),
    check: async (d) => {
      const jobId = await useBackupsStore.getState().check(d.id, 5);
      if (jobId) setDialog({ kind: 'log', title: `Checking ${d.name}`, jobId, doing: 'Checking' });
    },
    dialogs: (
      <>
        {dialog?.kind === 'job' ? <JobEditor job={dialog.job} destinations={destinations} preset={dialog.preset} onClose={closeDialog} /> : null}
        {dialog?.kind === 'destination' ? <DestinationDialog destination={dialog.destination} onClose={closeDialog} /> : null}
        {dialog?.kind === 'log' ? <BackupLogDialog title={dialog.title} jobId={dialog.jobId} backup={dialog.backup} doing={dialog.doing} onClose={closeDialog} /> : null}
      </>
    ),
  };
}
