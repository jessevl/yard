/**
 * @file serverStats.test.ts
 * @description About's "This server": the last backup is the newest run that worked over every job and destination, and history points become a sparkline's, oldest first, named by day.
 */
import { describe, expect, it } from 'vitest';
import type { BackupJob, RunView } from '@/api';
import { lastBackup, points } from './serverStats';

const run = (id: string, finishedAt: string): RunView => ({ id, finishedAt, destination: `d-${id}`, totalBytes: 1 }) as RunView;
const job = (...runs: Array<RunView | undefined>): BackupJob => ({ status: { destinations: runs.map((lastSuccess) => ({ lastSuccess })) } }) as unknown as BackupJob;

describe('lastBackup', () => {
  it('takes the newest run that worked anywhere', () => {
    const jobs = [job(run('a', '2026-12-10T02:00:00Z'), undefined), job(run('b', '2026-12-14T02:00:00Z')), job()];
    expect(lastBackup(jobs)?.id).toBe('b');
  });

  it('is nothing before a first backup', () => {
    expect(lastBackup([job(undefined), job()])).toBeNull();
    expect(lastBackup([])).toBeNull();
  });
});

describe('points', () => {
  it('keeps the values in order and names each by its day', () => {
    const day = Date.UTC(2026, 11, 14, 12) / 1000;
    const out = points([[day, 10], [day + 86_400, 12]]);
    expect(out.map((p) => p.value)).toEqual([10, 12]);
    expect(out[0]?.at).toMatch(/14/);
    expect(points(undefined)).toEqual([]);
  });
});
