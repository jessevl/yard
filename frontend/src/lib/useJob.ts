/**
 * @file useJob.ts
 * @description Follows one job for as long as the component is mounted: its record (read once, then `jobs/<id>` keeps it current) and its log (streamed from the first line). When the log stream ends without saying how the job ended, the record is read again so the screen never stays on "running".
 * Used by: the deploy progress view and the app action notices.
 */
import { useEffect, useState } from 'react';
import { followJobLog, type Job } from '@/api';
import { useJobsStore } from '@/stores/jobsStore';
import { useTopic } from './useTopic';

/** Log lines start with a UTC timestamp; the view shows the text after it. */
export function stripStamp(line: string): string {
  return line.replace(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z\s?/, '');
}

/** The raw log without the runner's own "Started host.updates.install." line, which says nothing to a person. */
export function plainLog(lines: readonly string[]): string[] {
  return lines.map(stripStamp).filter((l) => !/^Started [a-z][\w.-]*\.$/.test(l));
}

export function useJob(id: string | null, options: { log?: boolean } = {}): { job: Job | undefined; lines: string[] } {
  const job = useJobsStore((s) => (id ? s.jobs[id] : undefined));
  const [lines, setLines] = useState<{ id: string; lines: string[] }>({ id: '', lines: [] });
  const wantLog = options.log ?? false;

  useEffect(() => {
    if (id) void useJobsStore.getState().loadJob(id);
  }, [id]);
  useTopic<Job>(id ? `jobs/${id}` : null, (message) => useJobsStore.getState().applyJob(message));

  useEffect(() => {
    if (!id || !wantLog) return;
    const collected: string[] = [];
    return followJobLog(id, {
      onLine: (line) => {
        collected.push(line);
        setLines({ id, lines: [...collected] });
      },
      onEnd: (final) => {
        if (final) useJobsStore.getState().applyJob(final);
        else void useJobsStore.getState().loadJob(id);
      },
    });
  }, [id, wantLog]);

  return { job, lines: lines.id === id ? lines.lines : [] };
}
