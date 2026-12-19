/**
 * @file pickerModel.ts
 * @description What the folder picker lists: the storage map's folders grouped by disk (the app's own App data and Files, the folders and the shares), each with its name, a "shared" or "this app's files" note and its size; whether a folder can be made on a disk; the backup disk, listed but off; what a typed host path or a named store is; and how the button names the current choice. Pure, so the groups, the search and the free-text rule are tested.
 * Used by: FolderPicker (the Folders editor) and the restore panel's FolderChooser.
 */
import type { MapDisk, StorageMap } from '@/api';
import { appPartRole } from '@/lib/storageMapText';
import type { SpaceKind } from '@/ui/space/kinds';

export interface PickOption {
  /** The path on the server the folder is mounted from. */
  value: string;
  name: string;
  /** "shared", "this app's files" or empty. */
  note: string;
  bytes: number | null;
  kind: SpaceKind;
  shared: boolean;
}

export interface PickGroup {
  disk: MapDisk;
  options: PickOption[];
  /** A folder can be made on it: Yard's own, attached and mounted, not the backup disk. */
  canCreate: boolean;
  /** Why it cannot be chosen; null when it can. */
  blocked: string | null;
  /** A line under the options (the system disk is small). */
  hint: string;
}

/** Every folder the app could use, by disk (with no app, only the folders and shares: what a restore can be put in); the disks without a folder still show, so a new one can be made there. */
export function groupsOf(map: StorageMap | null, app: { slug: string; name: string } | null): PickGroup[] {
  return (map?.disks ?? [])
    .filter((d) => d.role === 'system' || d.role === 'data' || d.role === 'backup')
    .map<PickGroup>((disk) => {
      const seen = new Set<string>();
      const options: PickOption[] = [];
      for (const part of disk.parts) {
        if (!part.path || seen.has(part.path)) continue;
        if (part.kind === 'app') {
          if (!app || part.ref !== app.slug || part.inFolder) continue; // a piece of a shared folder is not a place of its own to choose
          const files = appPartRole(part, disk) === 'files';
          options.push({ value: part.path, name: files ? `${app.name}'s files` : `${app.name}'s app data`, note: files ? "this app's files" : '', bytes: part.bytes, kind: files ? 'files' : 'appData', shared: false });
        } else if (part.kind === 'folder' || part.kind === 'share') {
          options.push({ value: part.path, name: part.label, note: part.kind === 'share' ? 'shared' : '', bytes: part.bytes, kind: 'files', shared: part.kind === 'share' });
        } else continue;
        seen.add(part.path);
      }
      const backup = disk.role === 'backup';
      return {
        disk,
        options: backup ? [] : options,
        canCreate: !backup && disk.attached && disk.mounted,
        blocked: backup ? "Only for Yard's backups" : null,
        hint: disk.role === 'system' && disk.use.includes('apps') ? 'Fast and small: best for app data, not for large files.' : '',
      };
    });
}

/** The options a search keeps: a name or a path that contains the text; a disk that has none left is dropped. Empty text keeps everything. */
export function filterGroups(groups: readonly PickGroup[], query: string): PickGroup[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...groups];
  return groups
    .map((g) => ({ ...g, options: g.options.filter((o) => o.name.toLowerCase().includes(q) || o.value.toLowerCase().includes(q)) }))
    .filter((g) => g.options.length > 0);
}

/** What a typed text stands for: a path on the server (starts with / . ~ or $) or the name of a Docker store; null for nothing typed or a path the list already has. */
export function typedChoice(text: string, groups: readonly PickGroup[]): { source: string; kind: 'bind' | 'volume' } | null {
  const source = text.trim();
  if (!source || groups.some((g) => g.options.some((o) => o.value === source))) return null;
  return { source, kind: /^[/.~$]/.test(source) ? 'bind' : 'volume' };
}

/** The folder name for a new folder as a path on its disk: lower case, words joined by hyphens. */
export function folderPath(name: string): string {
  return name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

export interface Current {
  name: string;
  /** The path on the server, or what Docker keeps. */
  path: string;
  kind: SpaceKind;
  disk: MapDisk | null;
}

/** How the picker's button names what a row points at now: a folder of the list by its name and disk, else the typed text as it is. */
export function currentOf(source: string, kind: 'bind' | 'volume', groups: readonly PickGroup[], map: StorageMap | null): Current | null {
  if (!source) return null;
  for (const g of groups) {
    const hit = g.options.find((o) => o.value === source);
    if (hit) return { name: hit.name, path: source, kind: hit.kind, disk: g.disk };
  }
  if (kind === 'volume') return { name: source, path: 'Kept by Docker', kind: 'appData', disk: map?.disks.find((d) => d.role === 'system') ?? null };
  // A folder the list does not have: the disk whose folder it sits inside, when one does.
  const inside = groups.flatMap((g) => g.options.map((o) => ({ g, o }))).find(({ o }) => source.startsWith(`${o.value}/`));
  return { name: source.split('/').filter(Boolean).pop() ?? source, path: source, kind: 'other', disk: inside?.g.disk ?? null };
}
