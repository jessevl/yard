/**
 * @file backupText.ts
 * @description Words for backups: the status chip of a job or run, its schedule, retention and sources as sentences, the duration, and which run a job row reports (the failing one when any destination fails, else the newest).
 * Used by: the Backups screens (features/backups) and the Overview Backups card; kept in lib so feature folders do not import each other.
 */
import type { BackupJob, CoverageItem, Destination, DestinationKind, JobHealth, JobSources, RunView, BackupSchedule } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';
import type { Status } from '@/ui/status';

const HEALTH: Record<JobHealth, Status> = {
  succeeded: { tone: 'ok', icon: 'check', label: 'Succeeded' },
  warning: { tone: 'warn', icon: 'alert', label: 'Warning' },
  failed: { tone: 'bad', icon: 'x', label: 'Failed' },
  waiting: { tone: 'info', icon: 'dot', label: 'Waiting for the disk' },
  running: { tone: 'info', icon: 'spin', label: 'Running' },
  cancelled: { tone: 'neutral', icon: 'stop', label: 'Stopped' },
  never: { tone: 'neutral', icon: 'dot', label: 'Not run yet' },
};

export function healthStatus(health: JobHealth | string): Status {
  return HEALTH[health as JobHealth] ?? { tone: 'neutral', icon: 'dot', label: health || 'Unknown' };
}

const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

export function scheduleText(schedule: BackupSchedule): string {
  if (schedule.kind === 'daily') return `Every day ${schedule.time}`;
  if (schedule.kind === 'weekly') return `Every ${DAYS[schedule.weekday] ?? 'week'} ${schedule.time}`;
  return `On schedule ${schedule.cron}`;
}

export function retentionText(job: Pick<BackupJob, 'retention'>): string {
  const { daily, weekly, monthly } = job.retention;
  const parts = [daily > 0 ? `${daily} daily` : '', weekly > 0 ? `${weekly} weekly` : '', monthly > 0 ? `${monthly} monthly` : ''].filter(Boolean);
  return parts.length > 0 ? `keeps ${parts.join(', ')}` : 'keeps everything';
}

/** "Immich, Drift + 2 folders + Yard settings". */
/** A folder by its own name ("/mnt/data/family" is "Family"): people know their folders by name, not by path. */
export function folderLabel(path: string): string {
  const last = path.split('/').filter(Boolean).pop() ?? path;
  return last.charAt(0).toUpperCase() + last.slice(1);
}

export function sourcesText(sources: JobSources, names: Record<string, string> = {}): string {
  const parts: string[] = [];
  if (sources.apps.length > 0) parts.push(sources.apps.map((a) => names[a.slug] ?? a.slug).join(', '));
  if (sources.folders.length > 0) parts.push(sources.folders.length === 1 ? folderLabel(sources.folders[0] ?? '') : `${sources.folders.length} folders`);
  if (sources.settings) parts.push('Yard and host settings');
  return parts.length > 0 ? parts.join(' + ') : 'Nothing chosen';
}

export function destinationsText(job: Pick<BackupJob, 'destinations'>, destinations: readonly Destination[]): string {
  const names = job.destinations.map((id) => destinations.find((d) => d.id === id)?.name ?? 'a removed destination');
  return names.length > 0 ? names.join(' and ') : 'no destination';
}

export function formatDuration(seconds: number): string {
  if (seconds < 1) return 'under a second';
  if (seconds < 60) return `${Math.round(seconds)} s`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  return `${hours} h ${minutes % 60} min`;
}

/** The run a job row reports: a failed or warning one first (so a problem is never hidden behind a good destination), else the newest. */
export function reportedRun(job: BackupJob): RunView | null {
  const runs = job.status.destinations.map((d) => d.last).filter((r): r is RunView => r !== null);
  const bad = runs.find((r) => r.status === 'failed') ?? runs.find((r) => r.status === 'warning');
  if (bad) return bad;
  return runs.sort((a, b) => b.startedAt.localeCompare(a.startedAt))[0] ?? null;
}

/** "2.1 GB changed in 6 min", or '' when the run has nothing to tell yet. */
export function changedText(run: RunView | null): string {
  if (!run || run.status === 'running' || run.status === 'waiting') return '';
  if (run.status === 'failed') return '';
  return `${formatBytes(run.changedBytes)} changed in ${formatDuration(run.duration)}`;
}

/** Plain words for why a run did not succeed; the server's sentence when it gave one. */
export function problemText(run: RunView | null, health: JobHealth): string {
  if (health === 'waiting') return 'The backup disk is not connected. Yard catches up when it is back.';
  if (health !== 'failed' && health !== 'warning') return '';
  return run?.error || (health === 'failed' ? 'The last run did not finish. Open the log for details.' : 'The last run finished with problems. Open the log for details.');
}

export function restorePointsOf(job: BackupJob): number {
  return Math.max(0, ...job.status.destinations.map((d) => d.last?.restorePoints ?? 0));
}

/** Apps and folders no enabled backup covers and the person has not set aside. */
export function uncoveredItems(items: readonly CoverageItem[]): CoverageItem[] {
  // An app's own files folder is part of the app: it is named with the app, never as a second place to add.
  return items.filter((i) => !i.covered && !i.ignored && !i.owner);
}

/** "15 places not backed up": the one wording of the count, for every page that shows it. */
export function placesNotBackedUp(count: number): string {
  return count === 1 ? '1 place not backed up' : `${count} places not backed up`;
}

/** The names of the first places, "A, B and C". */
export function nameList(names: readonly string[]): string {
  return names.length > 1 ? `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}` : (names[0] ?? '');
}

/**
 * The one sentence for what no backup covers, from the same list the Backups page shows: three places or fewer are
 * named ("A and B are not backed up."), more give the count and the first three ("15 places not backed up, among them A, B and C.").
 */
export function uncoveredSentence(items: readonly CoverageItem[]): string {
  const open = uncoveredItems(items);
  if (open.length === 0) return 'Everything that matters is backed up.';
  const names = open.map((i) => i.name);
  if (open.length <= 3) return `${nameList(names)} ${open.length === 1 ? 'is' : 'are'} not backed up.`;
  return `${placesNotBackedUp(open.length)}, among them ${nameList(names.slice(0, 3))}.`;
}

/** Cloud and network destinations: not a disk or a folder on this server, so they are off-site and need the recovery key to be read elsewhere. */
export function isOffsite(kind: DestinationKind): boolean {
  return kind === 's3' || kind === 'sftp' || kind === 'azure';
}

/** Whether a destination can be written to right now, as a status. A USB disk that is not attached is neutral (Yard catches up), anything else unreachable is a failure. */
export function reachStatus(d: Destination): Status {
  if (d.gone) return { tone: 'bad', icon: 'x', label: 'Backups gone' };
  if (d.available) return { tone: 'ok', icon: 'check', label: 'Reachable' };
  if (d.kind === 'usb') return { tone: 'neutral', icon: 'stop', label: 'Not attached' };
  return { tone: 'bad', icon: 'x', label: 'Not reachable' };
}

/** The last integrity check found problems; false when there was none yet. */
export function checkFailed(d: Destination): boolean {
  return Boolean(d.lastCheck && !d.lastCheck.ok);
}

export function checkText(d: Destination): string {
  if (!d.lastCheck) return 'not checked yet';
  const when = formatDateTime(d.lastCheck.at);
  return d.lastCheck.ok ? `last integrity check ${when}, no errors` : `last integrity check ${when} found ${d.lastCheck.errors} ${d.lastCheck.errors === 1 ? 'problem' : 'problems'}`;
}

/** The "What to restore" value that puts back a whole backup run (apps, folders and settings). */
export const EVERYTHING = 'everything:';

export interface SourceOption {
  value: string;
  label: string;
  /** The app's slug when the source is an app. */
  app: string | null;
}

/** What a backup can restore from: its apps, folders and, when included, Yard's settings. The values are the restore points' source tags. */
export function sourceOptions(job: BackupJob, appNames: Record<string, string>): SourceOption[] {
  const count = job.sources.apps.length + job.sources.folders.length + (job.sources.settings ? 1 : 0);
  // Folders first: the pictures and documents people ask for live there; an app's own data is the second thought.
  return [
    ...(count > 1 ? [{ value: EVERYTHING, label: 'Everything in this backup', app: null }] : []),
    ...job.sources.folders.map((f) => ({ value: `folder:${f}`, label: folderLabel(f), app: null })),
    ...job.sources.apps.map((a) => ({ value: `app:${a.slug}`, label: appNames[a.slug] ?? a.slug, app: a.slug })),
    ...(job.sources.settings ? [{ value: 'settings', label: 'Yard and host settings', app: null }] : []),
  ];
}

/** The restore source of a restore point's `source` tag ("app:immich", "folder:/mnt/x", "settings"), for restoring straight from a destination when no backup names it any more. */
export function optionOfSource(value: string, appNames: Record<string, string>): SourceOption {
  if (value.startsWith('app:')) {
    const slug = value.slice(4);
    return { value, label: appNames[slug] ?? slug, app: slug };
  }
  if (value.startsWith('folder:')) return { value, label: folderLabel(value.slice(7)), app: null };
  if (value === 'settings') return { value, label: 'Yard and host settings', app: null };
  return { value, label: value, app: null };
}

const ORDER: Record<JobHealth, number> = { failed: 0, warning: 1, waiting: 2, running: 3, never: 4, cancelled: 5, succeeded: 5 };

/** Failing backups first. */
export function orderedJobs(jobs: readonly BackupJob[]): BackupJob[] {
  return [...jobs].sort((a, b) => ORDER[a.status.status] - ORDER[b.status.status]);
}
