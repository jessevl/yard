/**
 * @file appPanelText.ts
 * @description The words and joins of App detail's side panel: which backup jobs cover an app, and how a job's last result reads as a chip ("Today 03:00" green, "Failed" red). Pure, so the join is tested.
 * Used by: AppPanelSections.
 */
import type { App, BackupJob, JobHealth } from '@/api';
import type { Status } from '@/ui/status';

/** The enabled or disabled jobs whose sources name this app. */
export function jobsCovering(jobs: readonly BackupJob[] | null, slug: string): BackupJob[] {
  return (jobs ?? []).filter((job) => job.sources.apps.some((a) => a.slug === slug));
}

/** A job's last result as a chip; a job that never ran or is switched off says so. */
export function jobChip(job: Pick<BackupJob, 'enabled' | 'status'>, when: string): Status {
  if (!job.enabled) return { tone: 'neutral', icon: 'stop', label: 'Off' };
  const health: JobHealth = job.status.status;
  switch (health) {
    case 'succeeded':
      return { tone: 'ok', icon: 'check', label: when || 'Done' };
    case 'warning':
      return { tone: 'warn', icon: 'alert', label: 'Warnings' };
    case 'failed':
      return { tone: 'bad', icon: 'x', label: 'Failed' };
    case 'running':
      return { tone: 'info', icon: 'spin', label: 'Running' };
    case 'waiting':
      return { tone: 'neutral', icon: 'dot', label: 'Waiting' };
    case 'cancelled':
      return { tone: 'neutral', icon: 'stop', label: 'Stopped' };
    case 'never':
      return { tone: 'neutral', icon: 'dot', label: 'Not run yet' };
  }
}

/** The mounts a panel lists: folders and volumes, once each. */
export function dataMounts(app: Pick<App, 'containers'>) {
  const mounts = app.containers.flatMap((c) => c.mounts ?? []).filter((m) => m.type === 'bind' || m.type === 'volume');
  return [...new Map(mounts.map((m) => [`${m.type}:${m.type === 'volume' ? m.name || m.source : m.source}`, m])).values()];
}

/** When a job last finished, from its destinations latest runs; empty when it never ran. */
export function lastFinished(job: Pick<BackupJob, 'status'>): string {
  const times = job.status.destinations.map((d) => d.last?.finishedAt ?? '').filter(Boolean);
  return times.sort().at(-1) ?? '';
}
