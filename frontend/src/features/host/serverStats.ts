/**
 * @file serverStats.ts
 * @description "This server" on About, from what Yard already reads: the apps (running of all, and how many need a look), the space on the data disks with its last 30 days (the host's `storage_used` series), the newest backup that worked (when, its size, and its destination's stored size over 30 days), the people who can sign in (admins and members), the server's updates waiting and its uptime. Each part loads from its own store or read and shows as soon as it answers; one that fails is left out. `lastBackup` and `points` are pure.
 * Used by: AboutPage.
 */
import { useEffect, useState } from 'react';
import { getDestinationHistory, getHostHistory, type BackupJob, type Point, type RunView } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useHostStore } from '@/stores/hostStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { usePeopleStore } from '@/stores/peopleStore';
import type { SparklinePoint } from '@frameer/settings';

/** The newest run that worked, over every enabled job and destination. */
export function lastBackup(jobs: readonly BackupJob[]): RunView | null {
  let best: RunView | null = null;
  for (const job of jobs) {
    for (const dest of job.status.destinations ?? []) {
      const run = dest.lastSuccess;
      if (run?.finishedAt && (!best || run.finishedAt > best.finishedAt)) best = run;
    }
  }
  return best;
}

/** History points (unix seconds) as a sparkline's, each named by its day. */
export function points(series: ReadonlyArray<Point | readonly [number, number]> | undefined): SparklinePoint[] {
  return (series ?? []).map(([at, value]) => ({ at: new Date(at * 1000).toLocaleDateString(undefined, { day: 'numeric', month: 'short' }), value }));
}

export function useServerStats() {
  const apps = useAppsStore((s) => s.list?.counts ?? null);
  const storage = useHostStore((s) => s.storage);
  const summary = useHostStore((s) => s.summary);
  const jobs = useBackupsStore((s) => s.overview?.jobs ?? null);
  const people = usePeopleStore((s) => (s.loaded ? s.people : null));
  const updates = useHostUpdatesStore((s) => s.data?.counts ?? null);
  const [spaceTrend, setSpaceTrend] = useState<SparklinePoint[]>([]);
  const [backupTrend, setBackupTrend] = useState<SparklinePoint[]>([]);

  useEffect(() => {
    if (!useAppsStore.getState().list) void useAppsStore.getState().loadList();
    if (!useHostStore.getState().summary) void useHostStore.getState().load();
    if (!useBackupsStore.getState().overview) void useBackupsStore.getState().load();
    if (!usePeopleStore.getState().loaded) void usePeopleStore.getState().load();
    if (!useHostUpdatesStore.getState().data) void useHostUpdatesStore.getState().load();
    getHostHistory(['storage_used'], '30d').then(
      (history) => setSpaceTrend(points(history.series.storage_used)),
      () => setSpaceTrend([]),
    );
  }, []);

  const backup = jobs ? lastBackup(jobs) : null;
  const destination = backup?.destination ?? '';
  useEffect(() => {
    if (!destination) return;
    getDestinationHistory(destination, '30d').then(
      (history) => setBackupTrend(points(history.points)),
      () => setBackupTrend([]),
    );
  }, [destination]);

  return { apps, storage, summary, jobs, backup, people, updates, spaceTrend, backupTrend };
}
