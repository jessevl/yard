/**
 * @file chooserModel.ts
 * @description What the folder chooser needs beyond the picker's list: the default name of a restore folder ("Restored 8 Dec 2026"), the path of a folder below a disk's mount (what the browse endpoint takes), the full target from a picked folder and a name, and which of Yard's folders a path lies in (to say where files landed). Pure, so the words and paths are tested.
 * Used by: FolderChooser and the restore panel's RestoredPlace.
 */
import type { StorageMap } from '@/api';

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** "Restored 8 Dec 2026": the folder a restore makes by default, so two restores never mix. */
export function defaultRestoreName(now: Date = new Date()): string {
  return `Restored ${now.getDate()} ${MONTHS[now.getMonth()]} ${now.getFullYear()}`;
}

/** A folder name as typed: no slashes (a name is one level), no leading or trailing spaces or dots that hide it. */
export function cleanFolderName(name: string): string {
  return name.replace(/[\\/]+/g, '-').trim().replace(/^\.+/, '').trim();
}

/** The folder the files go into: the picked folder, and inside it the named one (the folder itself when no name is given). */
export function targetOf(parent: string, name: string): string {
  const base = parent.replace(/\/+$/, '');
  const leaf = cleanFolderName(name);
  if (!base) return '';
  return leaf ? `${base}/${leaf}` : base;
}

/** The path of abs below a disk's mount, as the browse endpoint takes it ('' is the top); null when abs is not on that disk. */
export function relOnMount(abs: string, mount: string): string | null {
  const root = mount.replace(/\/+$/, '');
  const p = abs.replace(/\/+$/, '');
  if (p === root) return '';
  return p.startsWith(`${root}/`) ? p.slice(root.length + 1) : null;
}

export interface Holder {
  /** Yard's folder (or share folder) the path lies in. */
  name: string;
  abs: string;
  disk: string;
  /** The names below that folder down to the path, outermost first. */
  below: string[];
}

/** Which of Yard's folders a path lies in (the deepest one), or null for a place Yard has no folder for (a USB disk typed by hand). */
export function holderOf(map: StorageMap | null, abs: string): Holder | null {
  const p = abs.replace(/\/+$/, '');
  let best: Holder | null = null;
  for (const disk of map?.disks ?? []) {
    for (const part of disk.parts) {
      if ((part.kind !== 'folder' && part.kind !== 'share') || !part.path) continue;
      const root = part.path.replace(/\/+$/, '');
      if (p !== root && !p.startsWith(`${root}/`)) continue;
      if (best && best.abs.length >= root.length) continue;
      best = { name: part.label, abs: root, disk: disk.name, below: p.slice(root.length).split('/').filter(Boolean) };
    }
  }
  return best;
}
