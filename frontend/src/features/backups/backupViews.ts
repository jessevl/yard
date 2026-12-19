/**
 * @file backupViews.ts
 * @description Pure helpers of the Backups look: how a source is copied in words, the size of a source and the disk it sits on from the storage map, a backup's overall word ("1 of 2 places failed"), and a destination's disk in the storage map. Sizes and disks are left out when the map does not know them.
 * Used by: JobCard, JobFlow, CoverageBanner, DestinationCard and the New backup and Restore steps.
 */
import type { BackupJob, Consistency, Destination, MapDisk, StorageMap } from '@/api';
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import type { Status } from '@/ui/status';

const COPY_WORDS: Record<Consistency, string> = { auto: 'as the app needs', dump: 'database first', stop: 'stopped while copying', live: 'copied while running' };

/** How an app is copied, in the words under its name. */
export function copyWords(consistency: Consistency): string {
  return COPY_WORDS[consistency] ?? '';
}

export interface SourceFacts {
  bytes: number | null;
  /** The disk the source sits on, when the map names exactly one. */
  disk: string | null;
}

/** Size and disk of an app or a folder from the storage map; a part that is not measured yet has no size. */
export function sourceFacts(map: StorageMap | null, kind: 'app' | 'folder', ref: string): SourceFacts {
  const found: { bytes: number | null; disk: MapDisk }[] = [];
  for (const disk of map?.disks ?? []) {
    for (const part of disk.parts) {
      const hit = kind === 'app' ? part.kind === 'app' && part.apps.includes(ref) : part.path !== '' && (part.path === ref || ref.startsWith(`${part.path}/`)) && part.kind !== 'app';
      if (hit) found.push({ bytes: part.bytes, disk });
    }
  }
  if (found.length === 0) return { bytes: null, disk: null };
  const measured = found.filter((f) => f.bytes !== null);
  const names = new Set(found.map((f) => f.disk.name));
  return { bytes: measured.length === found.length ? measured.reduce((sum, f) => sum + (f.bytes ?? 0), 0) : null, disk: names.size === 1 ? (found[0]?.disk.name ?? null) : null };
}

/** The disk of a map a destination writes to (a USB or local destination with a known serial). */
export function destinationDisk(map: StorageMap | null, destination: Destination): MapDisk | undefined {
  const serial = destination.config.diskSerial;
  return serial ? map?.disks.find((d) => d.serial === serial) : undefined;
}

export interface Overall {
  tone: StatusTone;
  label: string;
}

/** A backup's overall word: Done, Running, "1 of 2 places failed" and so on. */
export function overallWord(job: BackupJob, running: boolean): Overall {
  if (running || job.status.running) return { tone: 'quiet', label: 'Running' };
  const places = job.status.destinations;
  const bad = places.filter((d) => d.last?.status === 'failed' || d.last?.status === 'warning');
  if (bad.length > 0 && places.length > 1 && bad.length < places.length) return { tone: 'warn', label: `${bad.length} of ${places.length} places failed` };
  switch (job.status.status) {
    case 'succeeded':
      return { tone: 'ok', label: 'Done' };
    case 'warning':
      return { tone: 'warn', label: 'Finished with problems' };
    case 'failed':
      return { tone: 'bad', label: 'Failed' };
    case 'waiting':
      return { tone: 'quiet', label: 'Waiting for the disk' };
    case 'running':
      return { tone: 'quiet', label: 'Running' };
    case 'cancelled':
      return { tone: 'quiet', label: 'Stopped' };
    default:
      return { tone: 'quiet', label: 'Not run yet' };
  }
}

/** The Frameer tone of one of Yard's statuses. */
export function toneOfStatus(status: Status): StatusTone {
  return status.tone === 'ok' || status.tone === 'warn' || status.tone === 'bad' ? status.tone : 'quiet';
}

/** The total size of the chosen apps and folders, or null when any of them is not measured yet (a total that leaves one out would be wrong). */
export function chosenTotal(map: StorageMap | null, apps: readonly string[], folders: readonly string[]): number | null {
  const sizes = [...apps.map((slug) => sourceFacts(map, 'app', slug).bytes), ...folders.map((f) => sourceFacts(map, 'folder', f).bytes)];
  return sizes.length > 0 && sizes.every((b) => b !== null) ? sizes.reduce<number>((sum, b) => sum + (b ?? 0), 0) : null;
}

/** How an app can be copied, as the choices of its select. */
export const CONSISTENCY: readonly { value: Consistency; label: string }[] = [
  { value: 'auto', label: 'Automatic' },
  { value: 'dump', label: 'Dump the database' },
  { value: 'stop', label: 'Stop while copying' },
  { value: 'live', label: 'Copy while running' },
];
