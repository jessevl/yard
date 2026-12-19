/**
 * @file appSpace.ts
 * @description What the Apps list says about space: each app's app data and files from the storage map (its own part, folders and shares that name it, told apart by `appPartRole`), and the sum over every managed app by kind for the Storage tile. A part nobody measured yet counts nothing; an app with no measured part has no sizes, so the row stays empty rather than saying 0. Pure.
 * Used by: AppsPage, AppsSummary and AppsViews.
 */
import type { App, MapDisk, MapPart, StorageMap, UpdateState } from '@/api';
import { appPartRole, partId, placesOfApp } from '@/lib/storageMapText';
import { KIND_LABEL, type SpaceSegment } from '@/ui/space/kinds';

export interface AppSpace {
  /** Null when no part of that kind is measured. */
  appData: number | null;
  files: number | null;
}

function roleOf(part: MapPart, disk: MapDisk): 'appData' | 'files' {
  if (part.kind === 'app') return appPartRole(part, disk) === 'files' ? 'files' : 'appData';
  // A folder or share an app names holds its files.
  return 'files';
}

/** An app's two sizes, from the map; both null while the map is unknown or nothing is measured. */
export function appSpaceOf(map: StorageMap | null, app: Pick<App, 'slug' | 'name'>): AppSpace {
  const out: AppSpace = { appData: null, files: null };
  for (const { disk, part } of placesOfApp(map, app.slug, app.name)) {
    if (part.bytes === null) continue;
    const role = roleOf(part, disk);
    out[role] = (out[role] ?? 0) + part.bytes;
  }
  return out;
}

/** The Storage tile: every part of the managed apps once (a folder two apps share counts once), by kind, and the room of the disks that hold them. */
export function appsStorage(map: StorageMap | null, apps: readonly App[]): { segments: SpaceSegment[]; used: number; total: number } {
  const seen = new Set<string>();
  const sums = { appData: 0, files: 0 };
  const serials = new Set<string>();
  const all = apps.filter((a) => a.managed).flatMap((app) => placesOfApp(map, app.slug, app.name));
  // A folder some app names whole is counted; an app's piece of it then adds nothing (its bytes are the folder's).
  const wholeFolders = new Set(all.filter((x) => x.part.kind === 'folder' || x.part.kind === 'share').map((x) => x.part.ref));
  for (const { disk, part } of all) {
    serials.add(disk.serial);
    const id = `${partId(disk.serial, part)}~${part.role ?? ''}`;
    if (seen.has(id) || part.bytes === null || (part.inFolder && wholeFolders.has(part.inFolder.id))) continue;
    seen.add(id);
    sums[roleOf(part, disk)] += part.bytes;
  }
  const segments: SpaceSegment[] = [];
  if (sums.appData > 0) segments.push({ kind: 'appData', label: KIND_LABEL.appData, bytes: sums.appData });
  if (sums.files > 0) segments.push({ kind: 'files', label: KIND_LABEL.files, bytes: sums.files });
  const total = (map?.disks ?? []).filter((d) => serials.has(d.serial)).reduce((n, d) => n + d.bytes, 0);
  return { segments, used: sums.appData + sums.files, total };
}

/** The newest check among the apps' update states, or null before any. */
export function lastChecked(states: Record<string, UpdateState | undefined>): string | null {
  let best: string | null = null;
  for (const state of Object.values(states)) if (state?.checkedAt && (!best || state.checkedAt > best)) best = state.checkedAt;
  return best;
}
