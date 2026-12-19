/**
 * @file mediaDisks.ts
 * @description The disks the media setup's "Where" step lists: the ones set up for files can be chosen; the backup disk, a disk not set up for files and one that is not connected or not ready are listed with the reason. When media apps already exist their tree sits on one disk, and only that disk can be chosen ("Downloads and the library stay on one disk"). Also the disk Yard would pick today, which is preselected. Pure, so every reason is tested; the server checks the request again.
 * Also the warnings about the chosen Files disk: small (under 100 GB free) or the same disk as App data.
 * Used by: MediaSetupSheet, MediaWhereStep.
 */
import type { MapDisk, PrebuiltEntry, StorageMap } from '@/api';
import { formatBytes } from '@/lib/format';

export interface MediaDiskChoice {
  disk: MapDisk;
  /** Why the disk cannot be chosen; null when it can. */
  reason: string | null;
}

export const ONE_DISK = 'Downloads and the library stay on one disk';

/** The serial of the disk the installed media apps' tree is on, or null while there are none. */
export function existingTreeDisk(entries: readonly PrebuiltEntry[]): string | null {
  for (const e of entries) {
    const disk = e.state !== 'not-installed' ? (e.placement.files ?? e.placement.state) : null;
    if (disk) return disk.serial;
  }
  return null;
}

/** The disk Yard would pick for a new setup: the Files disk of any app to set up. */
export function suggestedDisk(entries: readonly PrebuiltEntry[], apps: readonly string[]): string | null {
  const entry = entries.find((e) => apps.includes(e.id));
  return (entry?.placement.files ?? entry?.placement.state)?.serial ?? null;
}

/** Every disk the map lists that holds files or could, the ones that can be chosen first. */
export function mediaChoices(map: StorageMap | null, existing: string | null): MediaDiskChoice[] {
  const choices = (map?.disks ?? [])
    .filter((d) => d.role === 'system' || d.role === 'data' || d.role === 'backup')
    .map<MediaDiskChoice>((disk) => {
      let reason: string | null = null;
      if (disk.role === 'backup') reason = "Only for Yard's backups";
      else if (existing !== null && disk.serial !== existing) reason = ONE_DISK;
      else if (!disk.attached) reason = 'Not connected';
      else if (!disk.mounted) reason = 'Not ready';
      else if (!disk.use.includes('files')) reason = 'Not set up for files';
      return { disk, reason };
    });
  return [...choices.filter((c) => !c.reason), ...choices.filter((c) => c.reason)];
}

/** What is selected at first: the existing tree's disk, else what Yard would pick, else the first disk that can be chosen. */
export function initialDisk(choices: readonly MediaDiskChoice[], existing: string | null, suggested: string | null): string {
  const open = choices.filter((c) => !c.reason);
  const wanted = existing ?? suggested;
  return open.find((c) => c.disk.serial === wanted)?.disk.serial ?? open[0]?.disk.serial ?? '';
}

/** A Files disk with less free space than this is warned about: a season of films is tens of gigabytes. */
export const SMALL_FILES_BYTES = 100e9;

/** Plain sentences of caution about the Files disk and the App data disk (empty when there is nothing to say). */
export function filesWarnings(files: MapDisk | undefined, appData: MapDisk | undefined): string[] {
  const out: string[] = [];
  if (!files) return out;
  if (files.free < SMALL_FILES_BYTES) out.push(`${files.name} has little room left (${formatBytes(files.free)} free). Films and downloads fill a disk quickly: choose a bigger disk if you have one.`);
  if (appData && appData.serial === files.serial) out.push(`${files.name} holds both the files and the apps' settings. If it fills up the apps stop working, and one failing disk loses both. A separate disk for files is safer.`);
  return out;
}
