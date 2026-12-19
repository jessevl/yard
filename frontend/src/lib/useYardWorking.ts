/**
 * @file useYardWorking.ts
 * @description Whether Yard is busy right now, as the screen's stores know it: an app deploying, updating, removing or restarting, an app action in flight, a backup running, or a host update or restart under way. The Yard mark in the rail bobs on it and the yard's crane moves with the same beat. It reads stores only; it loads nothing.
 * Used by: shell/AppShell (Rail), pictures/yard/useYardModel.
 */
import { isFinished } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useJobsStore } from '@/stores/jobsStore';

const BUSY = new Set(['deploying', 'updating', 'removing', 'restarting']);

export function useYardWorking(): boolean {
  const appBusy = useAppsStore((s) => s.list?.apps.some((a) => BUSY.has(a.state)) ?? false);
  // An action is in flight until its request has failed or its job has finished.
  const actionBusy = useJobsStore((s) =>
    Object.values(s.actions).some((run) => {
      if (!run || run.error) return false;
      const job = run.jobId ? s.jobs[run.jobId] : undefined;
      return !(job && isFinished(job));
    }),
  );
  const backupBusy = useBackupsStore((s) => s.overview?.jobs.some((j) => j.status.running || j.status.status === 'running') ?? false);
  const hostBusy = useHostUpdatesStore((s) => s.run !== null);
  return appBusy || actionBusy || backupBusy || hostBusy;
}
