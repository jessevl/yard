/**
 * @file useFolderUses.ts
 * @description What points at a folder: the shares that open it and the backup jobs that include its place, read through the API so Storage keeps to its own feature. Null while unknown.
 * Used by: FolderPanel and the Folders screen's remove dialog.
 */
import { useEffect, useState } from 'react';
import { getBackups, listShares, type BackupJob, type Folder as FolderRow, type Share } from '@/api';

/** The shares and backup jobs that point at a folder, or null while unknown. */
export interface FolderUses {
  shares: Share[];
  jobs: BackupJob[];
}

export function useFolderUses(folder: FolderRow): FolderUses | null {
  const [uses, setUses] = useState<FolderUses | null>(null);
  useEffect(() => {
    let live = true;
    Promise.all([listShares().catch(() => null), getBackups().catch(() => null)]).then(([shares, backups]) => {
      if (!live) return;
      setUses({
        shares: (shares?.shares ?? []).filter((s) => s.folder === folder.id),
        jobs: (backups?.jobs ?? []).filter((j) => j.sources.folders.includes(folder.abs)),
      });
    });
    return () => {
      live = false;
    };
  }, [folder.id, folder.abs]);
  return uses;
}
