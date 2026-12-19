/**
 * @file diskGroups.ts
 * @description The joins the Disks page draws from: a disk's parts folded into the groups of its card (app data, apps' files, folders and shares, the rest), the jar's layers, the "where new things go" strip with how many places are not backed up, what a backup disk holds, and "2 hours ago". Pure, so each sentence is tested without a screen.
 * Used by: the Disks page, its cards, the hero and the disk panel.
 */
import type { BackupsOverview, BackupState, Destination, MapDisk, MapPart, RunView, StorageMap } from '@/api';
import { appPartRole } from '@/lib/storageMapText';
import type { JarLayer } from '@/pictures/jars';
import { segmentsOfDisk } from '@/ui/space/kinds';
export { countedDisks, segmentsFor, serverTotals } from '@/lib/serverTotals';

export interface PartGroups {
  appData: MapPart[];
  appFiles: MapPart[];
  /** An app's own piece of a folder that apps share: listed under the folders, never added to their size. */
  inFolders: MapPart[];
  folders: MapPart[];
  /** Ubuntu, Docker and anything else Yard does not manage. */
  other: MapPart[];
}

/** A disk's parts in the groups its card shows. */
export function groupParts(disk: Pick<MapDisk, 'parts' | 'use'>): PartGroups {
  const groups: PartGroups = { appData: [], appFiles: [], inFolders: [], folders: [], other: [] };
  for (const part of disk.parts) {
    if (part.inFolder) groups.inFolders.push(part);
    else if (part.kind === 'app') (appPartRole(part, disk) === 'files' ? groups.appFiles : groups.appData).push(part);
    else if (part.kind === 'other') groups.other.push(part);
    else groups.folders.push(part);
  }
  return groups;
}

/** The size of parts added up; a part inside a folder is in the folder's size already and adds nothing. */
export const bytesOf = (parts: readonly MapPart[]): number => parts.reduce((sum, p) => sum + (p.inFolder ? 0 : (p.bytes ?? 0)), 0);

const NEEDS_BACKUP: readonly BackupState[] = ['uncovered', 'stale', 'failing'];

/** Parts a backup does not protect right now: never backed up, out of date or failing. Skipped by choice does not count. */
export function unprotected(parts: readonly MapPart[]): MapPart[] {
  return parts.filter((p) => !p.inFolder && NEEDS_BACKUP.includes(p.backup.state));
}

/** The jar's layers of a disk: each kind's share of the whole disk. */
export function layersOf(map: MapDisk | undefined): JarLayer[] | undefined {
  if (!map || map.bytes <= 0) return undefined;
  return segmentsOfDisk(map).map((s) => ({ kind: s.kind, percent: (s.bytes / map.bytes) * 100 }));
}

/** One cell of the "where new things go" strip. */
export interface Place {
  /** The disks new things of this kind go to, by name. */
  names: string[];
  /** "4 apps · 1.2 GB". */
  detail: string;
  /** Parts of this kind that no backup protects. */
  unprotected: number;
  /** Whether there are any parts to judge. */
  any: boolean;
}

const plural = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

const usable = (d: MapDisk) => d.attached && d.mounted && (d.role === 'system' || d.role === 'data');

/** Where new app data and new files go: the disks whose use says so, and what is on them now. */
export function wherePlaces(map: StorageMap | null, formatBytes: (n: number) => string): { appData: Place; files: Place } {
  const disks = (map?.disks ?? []).filter(usable);
  const dataDisks = disks.filter((d) => d.use.includes('apps'));
  const fileDisks = disks.filter((d) => d.use.includes('files'));
  const data = dataDisks.flatMap((d) => groupParts(d).appData);
  const appFiles = fileDisks.flatMap((d) => groupParts(d).appFiles);
  const folders = fileDisks.flatMap((d) => groupParts(d).folders);
  const filesWords = [appFiles.length ? plural(appFiles.length, 'app') : '', folders.length ? plural(folders.length, 'folder') : ''].filter(Boolean).join(', ');
  return {
    appData: { names: dataDisks.map((d) => d.name), detail: data.length ? `${plural(data.length, 'app')} · ${formatBytes(bytesOf(data))}` : 'Nothing yet', unprotected: unprotected(data).length, any: data.length > 0 },
    files: { names: fileDisks.map((d) => d.name), detail: filesWords ? `${filesWords} · ${formatBytes(bytesOf(appFiles) + bytesOf(folders))}` : 'Nothing yet', unprotected: unprotected([...appFiles, ...folders]).length, any: appFiles.length + folders.length > 0 },
  };
}

/** Every part on every disk that no backup protects. */
export function unprotectedPlaces(map: StorageMap | null): number {
  return unprotected((map?.disks ?? []).flatMap((d) => d.parts)).length;
}

/** What the backup disks hold, from the destinations that live on them and their last runs. */
export interface BackupHold {
  snapshots: number;
  /** The newest successful run on these disks. */
  last: RunView | null;
}

export function backupHold(serials: readonly string[], overview: BackupsOverview | null): BackupHold | null {
  if (!overview) return null;
  const dests: Destination[] = overview.destinations.filter((d) => d.config.diskSerial && serials.includes(d.config.diskSerial));
  if (dests.length === 0) return null;
  const ids = new Set(dests.map((d) => d.id));
  let last: RunView | null = null;
  for (const job of overview.jobs)
    for (const status of job.status.destinations) {
      const run = status.lastSuccess;
      if (run && ids.has(status.destination) && (!last || run.finishedAt > last.finishedAt)) last = run;
    }
  return { snapshots: dests.reduce((n, d) => n + (d.usage?.snapshots ?? 0), 0), last };
}

/** "2 hours ago", "just now", "3 days ago". */
export function agoText(iso: string, now: Date = new Date()): string {
  const then = new Date(iso.includes('T') ? iso : iso.replace(' ', 'T'));
  if (!iso || Number.isNaN(then.getTime())) return '';
  const minutes = Math.max(0, Math.round((now.getTime() - then.getTime()) / 60000));
  if (minutes < 2) return 'just now';
  if (minutes < 60) return `${minutes} minutes ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 36) return `${hours} ${hours === 1 ? 'hour' : 'hours'} ago`;
  return `${Math.round(hours / 24)} days ago`;
}
