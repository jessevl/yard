/**
 * @file pickerChoices.ts
 * @description What the New backup picker offers besides apps: the shares and Yard folders the storage map knows, each with its disk, its size (null while it is being measured) and whether a backup covers it already. Pure, so the list is tested without a screen.
 * Used by: JobPicker.
 */
import type { BackupState, StorageMap } from '@/api';

export interface FolderChoice {
  kind: 'share' | 'folder';
  /** The full path the job stores; shown only as a detail. */
  path: string;
  name: string;
  disk: string;
  bytes: number | null;
  /** Why there is no size: 'measuring' or something else. */
  measuring: boolean;
  backup: BackupState;
}

/** Shares first, then folders, each by name; a folder that is also a share shows once, as the share. */
export function folderChoices(map: StorageMap | null): FolderChoice[] {
  const seen = new Set<string>();
  const out: FolderChoice[] = [];
  for (const disk of map?.disks ?? []) {
    for (const part of disk.parts) {
      if ((part.kind !== 'share' && part.kind !== 'folder') || !part.path || seen.has(part.path)) continue;
      seen.add(part.path);
      out.push({ kind: part.kind, path: part.path, name: part.label, disk: disk.name, bytes: part.bytes, measuring: part.bytes === null && part.state === 'measuring', backup: part.backup.state });
    }
  }
  return out.sort((a, b) => (a.kind === b.kind ? a.name.localeCompare(b.name) : a.kind === 'share' ? -1 : 1));
}
