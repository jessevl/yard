/**
 * @file jobForm.ts
 * @description The job editor's draft: what to back up (apps with their consistency and whether their own files come along, folders, Yard settings), where (one or more destinations), when (daily, weekly or a cron line) and how long to keep. Converts a job to a draft and back, and says what is missing in a sentence before anything is sent.
 * Used by: JobEditor.
 */
import type { BackupJob, Consistency, JobInput, Retention } from '@/api';

export interface JobDraft {
  name: string;
  enabled: boolean;
  apps: Record<string, Consistency>;
  /** Apps whose own files folders this backup leaves out. */
  skipFiles: string[];
  folders: string;
  settings: boolean;
  destinations: string[];
  kind: 'daily' | 'weekly' | 'custom';
  time: string;
  weekday: number;
  cron: string;
  retention: Retention;
  dumpMode: Consistency;
}

export const DEFAULT_RETENTION: Retention = { daily: 7, weekly: 4, monthly: 12 };

export function emptyDraft(destinations: string[] = []): JobDraft {
  return { name: '', enabled: true, apps: {}, skipFiles: [], folders: '', settings: false, destinations, kind: 'daily', time: '02:00', weekday: 0, cron: '0 2 * * *', retention: { ...DEFAULT_RETENTION }, dumpMode: 'auto' };
}

export function draftOf(job: BackupJob): JobDraft {
  const { schedule } = job;
  return {
    name: job.name,
    enabled: job.enabled,
    apps: Object.fromEntries(job.sources.apps.map((a) => [a.slug, a.consistency])),
    skipFiles: job.sources.apps.filter((a) => a.skipFiles).map((a) => a.slug),
    folders: job.sources.folders.join('\n'),
    settings: job.sources.settings,
    destinations: [...job.destinations],
    kind: schedule.kind,
    time: schedule.kind === 'custom' ? '02:00' : schedule.time,
    weekday: schedule.kind === 'weekly' ? schedule.weekday : 0,
    cron: schedule.kind === 'custom' ? schedule.cron : '0 2 * * *',
    retention: { ...job.retention },
    dumpMode: job.dumpMode,
  };
}

export function foldersOf(text: string): string[] {
  return [...new Set(text.split('\n').map((line) => line.trim()).filter(Boolean))];
}

/** What is wrong with the draft, in a sentence a person can act on; null when it can be sent. */
export function draftProblem(draft: JobDraft, system: boolean): string | null {
  if (!draft.name.trim()) return 'Choose what to back up and where, or type a name.';
  if (!system && Object.keys(draft.apps).length === 0 && foldersOf(draft.folders).length === 0 && !draft.settings) return 'Choose at least one app, folder or Yard’s settings to back up.';
  const bad = foldersOf(draft.folders).find((f) => !f.startsWith('/'));
  if (bad) return `The folder ${bad} must be a full path starting with /.`;
  if (draft.destinations.length === 0) return 'Choose at least one place to keep the backup.';
  if (draft.kind !== 'custom' && !/^([01]\d|2[0-3]):[0-5]\d$/.test(draft.time)) return 'Choose a time of day.';
  if (draft.kind === 'custom' && draft.cron.trim().split(/\s+/).length !== 5) return 'A custom schedule needs five fields, such as 0 2 * * *.';
  const { daily, weekly, monthly } = draft.retention;
  if ([daily, weekly, monthly].some((n) => !Number.isInteger(n) || n < 0)) return 'Counts to keep are whole numbers, zero or more.';
  if (daily + weekly + monthly === 0) return 'Keep at least one restore point.';
  return null;
}

export function inputOf(draft: JobDraft): JobInput {
  return {
    name: draft.name.trim(),
    enabled: draft.enabled,
    sources: {
      apps: Object.entries(draft.apps).map(([slug, consistency]) => (draft.skipFiles.includes(slug) ? { slug, consistency, skipFiles: true } : { slug, consistency })),
      folders: foldersOf(draft.folders),
      settings: draft.settings,
    },
    destinations: draft.destinations,
    schedule: draft.kind === 'daily' ? { kind: 'daily', time: draft.time } : draft.kind === 'weekly' ? { kind: 'weekly', time: draft.time, weekday: draft.weekday } : { kind: 'custom', cron: draft.cron.trim() },
    retention: draft.retention,
    dumpMode: draft.dumpMode,
  };
}
