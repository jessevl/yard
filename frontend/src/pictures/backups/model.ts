/**
 * @file model.ts
 * @description What the backup pictures show: the three places a copy lives (the box, a disk here, off-site) each with a light for how fresh its newest good copy is, the trip's state while a run goes or after a failure, and the layers of a backup's restore points. Pure, from the backups overview; the words that sit under each picture come from here too. Freshness: up to 36 hours green, up to 7 days orange, older or failed red, nothing configured dashed.
 * Used by: pictures/backups (the canvases and boxes), features/backups, features/overview/BackupsCard.
 */
import type { BackupJob, BackupsOverview, Destination, DestinationKind } from '@/api';
import { formatDateTime, parseTime } from '@/lib/format';
import { restorePointsOf } from '@/lib/backupText';
import { capped } from '@/pictures/kit/steps';

export type PlaceKey = 'box' | 'disk' | 'offsite';
export type PlaceLamp = 'ok' | 'warn' | 'bad' | 'off';

export interface Place {
  key: PlaceKey;
  title: string;
  /** The light; null when nothing is configured for the place (a dashed outline, no light). */
  lamp: PlaceLamp | null;
  /** Whether the thing is there to draw solid (a disk that is not attached is dashed). */
  present: boolean;
  /** The words under the picture. */
  words: string;
}

const HOUR = 3_600_000;
export const FRESH_MS = 36 * HOUR;
export const STALE_MS = 7 * 24 * HOUR;

const KINDS: Record<'disk' | 'offsite', readonly DestinationKind[]> = { disk: ['local', 'usb'], offsite: ['s3', 'sftp', 'azure'] };

interface Freshness {
  lamp: PlaceLamp;
  words: string;
}

/** How fresh the newest good copy on these destinations is, and the words for it. */
function freshness(ids: ReadonlySet<string>, jobs: readonly BackupJob[], now: number): Freshness {
  let success: string | null = null;
  let failed: string | null = null;
  for (const job of jobs) {
    for (const d of job.status.destinations) {
      if (!ids.has(d.destination)) continue;
      if (d.lastSuccess && (success === null || d.lastSuccess.finishedAt > success)) success = d.lastSuccess.finishedAt;
      if (d.last?.status === 'failed' && (failed === null || d.last.startedAt > failed)) failed = d.last.startedAt;
    }
  }
  const failedSince = failed !== null && (success === null || failed > success);
  if (success === null) return failedSince ? { lamp: 'bad', words: 'Failed · no copy yet' } : { lamp: 'warn', words: 'No copy yet' };
  const age = now - parseTime(success).getTime();
  const when = formatDateTime(success);
  if (failedSince) return { lamp: 'bad', words: `Failed last run · last copy ${when}` };
  if (age <= FRESH_MS) return { lamp: 'ok', words: `Copy from ${when}` };
  if (age <= STALE_MS) return { lamp: 'warn', words: `Last copy ${when}` };
  return { lamp: 'bad', words: `Last copy ${when}` };
}

function place(key: 'disk' | 'offsite', title: string, overview: BackupsOverview, now: number): Place {
  const dests: Destination[] = overview.destinations.filter((d) => KINDS[key].includes(d.kind));
  if (dests.length === 0) return { key, title, lamp: null, present: false, words: 'None yet' };
  const f = freshness(new Set(dests.map((d) => d.id)), overview.jobs, now);
  const attached = key === 'offsite' || dests.some((d) => d.available);
  if (attached) return { key, title, lamp: f.lamp, present: true, words: f.words };
  // A disk that is not attached cannot be better than orange: Yard catches up when it is back.
  return { key, title, lamp: f.lamp === 'bad' ? 'bad' : 'warn', present: false, words: `Not attached · ${f.words.charAt(0).toLowerCase()}${f.words.slice(1)}` };
}

/** The three places, in order. `appsRunning` is whether any app is running: the box's light is green while it is. */
export function placesModel(overview: BackupsOverview, now: number | Date = Date.now(), appsRunning = true): [Place, Place, Place] {
  const at = typeof now === 'number' ? now : now.getTime();
  return [
    { key: 'box', title: 'The box', lamp: appsRunning ? 'ok' : 'off', present: true, words: appsRunning ? 'Live data' : 'No apps running' },
    place('disk', 'A disk here', overview, at),
    place('offsite', 'Off-site', overview, at),
  ];
}

export type TripState = 'idle' | 'running' | 'failed';

/** The trip: a run going wins; else the last run of any backup having failed; else nothing to show. */
export function tripState(overview: BackupsOverview): TripState {
  if (overview.jobs.some((j) => j.status.running || j.status.status === 'running')) return 'running';
  if (overview.jobs.some((j) => j.status.status === 'failed')) return 'failed';
  return 'idle';
}

export interface LayersModel {
  /** Restore points drawn, 0..12 (a failed last night takes one of the twelve places as a gap). */
  points: number;
  failedLast: boolean;
}

export const MAX_LAYERS = 12;

export function layersModel(job: BackupJob, running = false): LayersModel {
  const failedLast = !running && !job.status.running && job.status.status === 'failed';
  return { points: capped(restorePointsOf(job), failedLast ? MAX_LAYERS - 1 : MAX_LAYERS), failedLast };
}

