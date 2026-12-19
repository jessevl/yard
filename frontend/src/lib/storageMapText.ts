/**
 * @file storageMapText.ts
 * @description The words and joins of the storage map (design section 11): a part's backup state as a chip with an icon and a word, a use as words, which disk a path lands on (the longest mount prefix), and whether a path sits inside something a backup covers. Pure, so each screen says the same thing and the joins are tested.
 * Used by: the Disks screen, an app's Data section, the deploy forms, Overview and Backups.
 */
import type { BackupState, Disk, DiskPurpose, MapDisk, MapPart, SizeState, StorageMap, UsagePlace } from '@/api';
import { friendlyDiskName } from '@/lib/diskName';
import { formatBytes, formatDateTime } from '@/lib/format';
import type { Status } from '@/ui/status';

/** A backup state as a chip; `none` (Ubuntu and other files) has no chip. */
export function backupChip(state: BackupState): Status | null {
  switch (state) {
    case 'covered':
      return { tone: 'ok', icon: 'check', label: 'Backed up' };
    case 'stale':
      return { tone: 'warn', icon: 'alert', label: 'Out of date' };
    case 'failing':
      return { tone: 'bad', icon: 'x', label: 'Failing' };
    case 'uncovered':
      return { tone: 'warn', icon: 'alert', label: 'Not backed up' };
    case 'skipped':
      return { tone: 'neutral', icon: 'stop', label: 'Skipped' };
    default:
      return null;
  }
}

export function lastBackupText(part: Pick<MapPart, 'backup'>): string {
  return part.backup.last ? formatDateTime(part.backup.last) : 'Never';
}

/** "App data", "Files" or "App data and files"; a backup disk says "Backups" where the caller knows the role. */
export function purposeWords(use: readonly DiskPurpose[]): string {
  if (use.includes('apps') && use.includes('files')) return 'App data and files';
  return use.includes('files') ? 'Files' : use.includes('apps') ? 'App data' : 'No use';
}

/** Whether an app part is the app's data or its files: the backend's role, else the old rule (a disk used for files only holds files). */
export function appPartRole(part: Pick<MapPart, 'role'>, disk: Pick<MapDisk, 'use'>): 'data' | 'files' {
  if (part.role) return part.role;
  return disk.use.length > 0 && disk.use.every((u) => u === 'files') ? 'files' : 'data';
}

const inside = (path: string, folder: string) => !!folder && (path === folder || path.startsWith(folder.endsWith('/') ? folder : `${folder}/`));

/** The mounted disk a host path lands on: the one whose mount is its longest prefix (the system disk is mounted at `/`). */
export function diskForPath(path: string, disks: readonly Disk[]): Disk | null {
  let best: Disk | null = null;
  for (const disk of disks) {
    if (!disk.mount || !disk.attached || !inside(path, disk.mount === '/' ? '/' : disk.mount)) continue;
    if (!best || disk.mount.length > best.mount.length) best = disk;
  }
  return best;
}

/** The folder or share part of the map that a path sits inside, if it is backed up (covered, out of date or failing: a job includes it). */
export function backupInside(path: string, map: StorageMap | null): MapPart | null {
  if (!map) return null;
  for (const disk of map.disks)
    for (const part of disk.parts) {
      if ((part.kind === 'folder' || part.kind === 'share') && part.backup.jobs.length > 0 && inside(path, part.path)) return part;
    }
  return null;
}

/** The deploy-time line for a folder: which disk it lands on, its use and free space, and its backup outlook. Null when the path lands on no known disk. */
export function placementLine(path: string, disks: readonly Disk[], map: StorageMap | null, formatBytes: (n: number) => string): string | null {
  const disk = diskForPath(path, disks);
  if (!disk) return null;
  const name = friendlyDiskName(disk);
  const use = disk.role === 'system' || disk.role === 'data' ? ` (${purposeWords(disk.use.length ? disk.use : ['apps'])})` : '';
  const free = disk.usage ? `, ${formatBytes(Math.max(0, disk.usage.size - disk.usage.used))} free` : '';
  const cover = backupInside(path, map);
  const outlook = cover ? `Inside ${cover.label}, backed up by ${cover.backup.jobs.join(' and ')}` : 'Not in a backup yet';
  return `On ${name}${use}${free}. ${outlook}.`;
}

/** What an app keeps, from the map: its own part per disk, and the folders and shares that name it. */
export interface AppPlace {
  disk: MapDisk;
  part: MapPart;
}

export function placesOfApp(map: StorageMap | null, slug: string, name: string): AppPlace[] {
  const places: AppPlace[] = [];
  // A folder the app owns a piece of is shown through that piece, not again as a whole.
  const owned = new Set<string>();
  for (const disk of map?.disks ?? []) for (const part of disk.parts) if (part.kind === 'app' && part.ref === slug && part.inFolder) owned.add(part.inFolder.id);
  for (const disk of map?.disks ?? [])
    for (const part of disk.parts) {
      if (part.kind === 'app' ? part.ref === slug : (part.kind === 'folder' || part.kind === 'share') && part.apps.includes(name) && !owned.has(part.ref)) places.push({ disk, part });
    }
  return places;
}

/** Where an app's files could go: its own part on an Apps-only disk while a Files disk exists. */
export function filesMove(map: StorageMap | null, places: readonly AppPlace[]): { from: AppPlace; to: MapDisk } | null {
  const to = map?.disks.find((d) => d.use.includes('files') && !d.use.includes('apps') && d.attached);
  const from = places.find((p) => p.part.kind === 'app' && p.disk.use.includes('apps') && !p.disk.use.includes('files'));
  return to && from ? { from, to } : null;
}

/**
 * Where an app's files could go: every attached, mounted disk for files other than the one they are on now. The system disk
 * counts, since it always keeps both uses; moving onto the disk that holds the app's state folds the files back into ./data.
 * Empty when the disk the files are on is not known.
 */
export function filesMoveTargets(map: StorageMap | null, filesSerial: string | null): MapDisk[] {
  if (!filesSerial) return [];
  return (map?.disks ?? []).filter((d) => d.use.includes('files') && (d.role === 'system' || d.role === 'data') && d.attached && d.mounted && d.serial !== filesSerial);
}

/**
 * Where an app's state could go: the Apps disks other than the one its own part is on, mounted. Null when the app keeps no
 * state on an Apps disk or there is no other one, so the screen offers nothing (this is rare: the system disk is usually
 * the fast one).
 */
export function stateTargets(map: StorageMap | null, places: readonly AppPlace[]): MapDisk[] {
  const from = places.filter((p) => p.part.kind === 'app' && p.disk.use.includes('apps'));
  if (from.length === 0) return [];
  const here = new Set(places.filter((p) => p.part.kind === 'app').map((p) => p.disk.serial));
  return (map?.disks ?? []).filter((d) => d.use.includes('apps') && (d.role === 'system' || d.role === 'data') && d.attached && d.mounted && !here.has(d.serial));
}

/** The one-line hint when an app's own data sits on an Apps-only disk while a Files disk exists. */
export function filesHint(map: StorageMap | null, places: readonly AppPlace[]): string | null {
  const move = filesMove(map, places);
  return move ? `Its files are on ${move.from.disk.name}. ${move.to.name} is for files.` : null;
}

/** The id of a part in the URL: its disk, kind and ref. */
export const partId = (serial: string, part: MapPart) => `${serial}~${part.kind}~${part.ref || part.label}${part.inFolder ? `~in~${part.inFolder.id}` : ''}`;

function joined(names: readonly string[]): string {
  return names.length < 2 ? (names[0] ?? '') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
}

/** What a part is, in one sentence. */
export function partSentence(part: MapPart, disk: MapDisk): string {
  const used = part.apps.length > 0 ? `Used by ${joined(part.apps)}.` : 'No app uses it.';
  switch (part.kind) {
    case 'app':
      if (part.inFolder) return `${part.label}’s part of the ${part.inFolder.name} folder on ${disk.name}. Its size is counted in the folder, not twice.`;
      return `${part.label}’s data on ${disk.name}.`;
    case 'share':
      return `A folder that a share serves, on ${disk.name}. ${used}`;
    case 'folder':
      return `A folder on ${disk.name}. ${used}`;
    default:
      return `Space on ${disk.name} used by things Yard does not manage.`;
  }
}

/**
 * What to print where a size goes: the size, or the one true reason there is none. "Measuring" only while a run that
 * includes it is going; "Not measured yet" when it waits (or the disk is away); "Could not measure" when the last try
 * failed, with the error as the hover text.
 */
export function sizeText(bytes: number | null, state?: SizeState, error?: string): { text: string; title?: string } {
  if (bytes !== null) return { text: formatBytes(bytes) };
  if (state === 'measuring') return { text: 'Measuring' };
  if (state === 'failed') return { text: 'Could not measure', title: error ? `Yard could not measure this: ${error}` : 'Yard could not measure this.' };
  return { text: 'Not measured yet' };
}

/** The state an app's size shows when some of its places have none: measuring, then pending, then failed. */
export function appSizeState(places: UsagePlace[] | undefined): { state: SizeState; error?: string } {
  const open = (places ?? []).filter((p) => p.bytes === null);
  const pick = (s: SizeState) => open.find((p) => p.state === s);
  if (pick('measuring')) return { state: 'measuring' };
  if (pick('pending') || open.length === 0) return { state: 'pending' };
  return { state: 'failed', error: pick('failed')?.error };
}
