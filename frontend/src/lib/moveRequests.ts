/**
 * @file moveRequests.ts
 * @description The pure parts of starting a move from the screens: which disks can receive files (a Files disk other than the current one) with their free space, and the plan request for an app's files, a folder, or a folder copied into an existing folder. The server checks everything again; this only offers sensible choices.
 * Used by: the part panel on Storage and the app panel's Data section.
 */
import { isSuiteId, type App, type Disk, type MoveRequest } from '@/api';
import { diskForPath } from '@/lib/storageMapText';

/** Bytes free on a disk, from its last usage reading; 0 when unknown. */
export function diskFree(disk: Pick<Disk, 'usage'>): number {
  return disk.usage ? Math.max(0, disk.usage.size - disk.usage.used) : 0;
}

/** The disks that can receive files: recorded, attached, mounted, for files, and not the one the data is on. */
export function filesTargets(disks: readonly Disk[], except: string): Disk[] {
  return disks.filter((d) => d.id && d.serial !== except && d.attached && d.mounted && !d.ejected && d.use.includes('files') && (d.role === 'data' || d.role === 'system'));
}

/**
 * An app's files to a Files disk. With no sources the server carries the app's labelled files folders (yard.files) and leaves its
 * state (./data) where it is; for an app without the label the person names the folder (a bind row's own Move).
 */
export function appFilesRequest(slug: string, destDisk: string, sources?: string[]): MoveRequest {
  return { kind: 'app-files', app: slug, destDisk, ...(sources ? { sources } : {}) };
}

/** True when the app labels bulk files (yard.files) and mounts one of them from the host: only then can Yard tell files from state. */
export function hasLabelledFiles(app: Pick<App, 'containers'>): boolean {
  return app.containers.some((c) => (c.files ?? []).some((f) => (c.mounts ?? []).some((m) => m.type === 'bind' && m.destination.replace(/\/+$/, '') === f)));
}

/** The serial of the disk an app's labelled files folder is on now, or null when it has none or the disk is unknown. */
export function filesDiskSerial(app: Pick<App, 'containers'>, disks: readonly Disk[]): string | null {
  for (const c of app.containers)
    for (const f of c.files ?? []) {
      const m = (c.mounts ?? []).find((x) => x.type === 'bind' && x.destination.replace(/\/+$/, '') === f);
      const disk = m ? diskForPath(m.source, disks) : null;
      if (disk) return disk.serial;
    }
  return null;
}

/** The suite apps (Harbour, Drift, Lighthouse, Reel): the apps whose files Yard knows, so their ./data (the database) is never moved as files. */
export const isSuiteApp = (slug: string): boolean => isSuiteId(slug);

/** An app's state to an Apps disk; Yard picks the app's state folders itself. */
export function appStateRequest(slug: string, destDisk: string): MoveRequest {
  return { kind: 'app-state', app: slug, destDisk };
}

export function folderRequest(folderId: string, destDisk: string): MoveRequest {
  return { kind: 'folder', folder: folderId, destDisk };
}

/** A folder's files copied into another existing folder; the first folder stays as it is. */
export function intoFolderRequest(source: string, destFolder: string): MoveRequest {
  return { kind: 'copy-in', sources: [source], destFolder };
}
