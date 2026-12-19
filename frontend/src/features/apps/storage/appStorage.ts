/**
 * @file appStorage.ts
 * @description What an app keeps, in two words: App data (settings and database: the app's own part on its disk, with the named Docker volumes counted in on the system disk) and Files (what people put in: the app's files part and the folders it uses), each with its disk, size and backup. Also which disks each could move to, and the folders inside the app with the kind each belongs to. Pure, so the joins are tested; every screen of an app's storage reads this.
 * Used by: the Overview tiles, the side panel's Storage section and the Settings tab's Storage card.
 */
import type { App, BackupJob, BackupState, Disk, MapDisk, MapPart, Placement, SizeState, StorageMap } from '@/api';
import { appPartRole, filesMove, filesMoveTargets, placesOfApp, stateTargets, type AppPlace } from '@/lib/storageMapText';
import { filesDiskSerial, hasLabelledFiles } from '@/lib/moveRequests';
import { KIND_LABEL, type SpaceKind } from '@/ui/space/kinds';
import { dataMounts, jobsCovering } from '../appPanelText';

export type StorageRole = 'data' | 'files';

export interface StoragePart {
  role: StorageRole;
  /** The disk it is on; null while the map does not say. */
  disk: MapDisk | null;
  /** Bytes, or null while not measured (see `state`). */
  bytes: number | null;
  state?: SizeState;
  error?: string;
  backup: BackupState;
  /** When the last backup of it finished. */
  last: string | null;
  /** The paths on the server it lives in. */
  paths: string[];
  /** The folders inside the app that reach it ("/config", "/books"). */
  folders: string[];
  /** The Yard folder the part lies inside, when it is the app's own piece of a folder other apps share. */
  inFolder?: string;
}

export interface AppStorage {
  data: StoragePart | null;
  files: StoragePart | null;
  /** The disks each part could move to; empty when there is nowhere to go. */
  dataTargets: MapDisk[];
  filesTargets: MapDisk[];
  /** True when Yard can move the app's files: they have a folder of their own, or the catalogue knows where inside the app data they are. */
  filesMovable: boolean;
  /** Every folder inside the app and what it holds. */
  folders: { destination: string; kind: SpaceKind; label: string; readOnly: boolean }[];
}

/** The worse of two backup states, so a part made of several reads as its weakest piece. */
const WORST: readonly BackupState[] = ['failing', 'stale', 'uncovered', 'covered', 'skipped', 'none'];
function worse(a: BackupState, b: BackupState): BackupState {
  return WORST.indexOf(a) <= WORST.indexOf(b) ? a : b;
}

const inside = (path: string, folder: string) => !!folder && (path === folder || path.startsWith(folder.endsWith('/') ? folder : `${folder}/`));

function join(role: StorageRole, places: readonly AppPlace[], mounts: readonly { source: string; destination: string }[]): StoragePart | null {
  if (places.length === 0) return null;
  const paths = places.map((p) => p.part.path).filter(Boolean);
  const unmeasured = places.find((p) => p.part.bytes === null);
  const parts: MapPart[] = places.map((p) => p.part);
  const last = parts.map((p) => p.backup.last).filter((d): d is string => !!d).sort().pop() ?? null;
  return {
    role,
    disk: places[0]?.disk ?? null,
    bytes: unmeasured ? null : parts.reduce((sum, p) => sum + (p.bytes ?? 0), 0),
    state: unmeasured?.part.state,
    error: unmeasured?.part.error,
    backup: parts.reduce<BackupState>((state, p) => worse(state, p.backup.state), 'none'),
    last,
    paths,
    inFolder: parts.every((p) => p.inFolder) ? parts[0]?.inFolder?.name : undefined,
    folders: [...new Set(mounts.filter((m) => paths.some((p) => inside(m.source, p))).map((m) => m.destination))],
  };
}

export function storageOf(input: { app: App; map: StorageMap | null; disks: readonly Disk[] | undefined; volumes: Record<string, number | undefined>; jobs: BackupJob[] | null; placement?: Placement | null }): AppStorage {
  const { app, map, disks, volumes, jobs, placement } = input;
  const mounts = dataMounts(app);
  const binds = mounts.filter((m) => m.type === 'bind');
  const places = placesOfApp(map, app.slug, app.name);
  const own = places.filter((p) => p.part.kind === 'app');
  const dataPlaces = own.filter((p) => appPartRole(p.part, p.disk) === 'data');
  // What people put in: the app's files part, and the folders and shares that name it.
  const filesPlaces = [...own.filter((p) => appPartRole(p.part, p.disk) === 'files'), ...places.filter((p) => p.part.kind !== 'app')];
  let data = join('data', dataPlaces, binds);
  let files = join('files', filesPlaces, binds);

  // Named Docker volumes are app data on the system disk.
  const named = mounts.filter((m) => m.type === 'volume');
  if (named.length > 0) {
    const sizes = named.map((m) => volumes[m.name || m.source]);
    const known = sizes.some((s) => s !== undefined);
    const bytes = sizes.reduce<number>((sum, s) => sum + (s ?? 0), 0);
    const covered = jobsCovering(jobs, app.slug).some((j) => j.enabled);
    const volumeBackup: BackupState = covered ? 'covered' : 'uncovered';
    const folders = named.map((m) => m.destination);
    if (data) {
      data = { ...data, bytes: data.bytes !== null && known ? data.bytes + bytes : data.bytes, backup: worse(data.backup, volumeBackup), folders: [...new Set([...data.folders, ...folders])] };
    } else {
      data = { role: 'data', disk: map?.disks.find((d) => d.role === 'system') ?? null, bytes: known ? bytes : null, state: known ? undefined : 'pending', backup: volumeBackup, last: null, paths: [], folders };
    }
  }

  // An app that has files (it labels them, or the catalogue knows them inside its app data) still has a Files part while the map
  // has not caught up: it shows as measuring, on the disk its files are on (the app data's disk when they are inside it).
  const labelled = hasLabelledFiles(app);
  const unsplit = !!placement?.filesInState;
  const hasFilesLabel = app.containers.some((c) => (c.files ?? []).length > 0);
  const ownSerial = filesDiskSerial(app, disks ?? []);
  const filesSerial = ownSerial ?? placement?.state?.serial ?? files?.disk?.serial ?? data?.disk?.serial ?? null;
  if (!files && (labelled || unsplit || hasFilesLabel)) {
    const labelledFolders = app.containers.flatMap((c) => c.files ?? []).map((f) => f.replace(/\/+$/, ''));
    files = { role: 'files', disk: map?.disks.find((d) => d.serial === filesSerial) ?? null, bytes: null, state: 'pending', backup: 'none', last: null, paths: [], folders: labelledFolders };
  }

  const move = filesMove(map, places);
  const hintTo = move ? [move.to] : [];
  const filesMovable = labelled || unsplit;
  const filesTargets = filesMovable ? [...new Map([...filesMoveTargets(map, filesSerial), ...hintTo].map((d) => [d.serial, d])).values()] : [];

  const kindOf = (source: string, isVolume: boolean): { kind: SpaceKind; label: string } => {
    if (isVolume || data?.paths.some((p) => inside(source, p))) return { kind: 'appData', label: KIND_LABEL.appData };
    if (files?.paths.some((p) => inside(source, p))) return { kind: 'files', label: KIND_LABEL.files };
    return { kind: 'other', label: 'Folder' };
  };
  return {
    data,
    files,
    dataTargets: stateTargets(map, places),
    filesTargets,
    filesMovable,
    folders: mounts.map((m) => ({ destination: m.destination, readOnly: !m.rw, ...kindOf(m.source, m.type === 'volume') })),
  };
}

/** The tag a backup state shows beside a part: the word and the dot's tone, or null for nothing to say. */
export function backupWord(state: BackupState): { tone: 'ok' | 'warn' | 'bad' | 'quiet'; text: string } | null {
  switch (state) {
    case 'covered':
      return { tone: 'ok', text: 'Backed up' };
    case 'stale':
      return { tone: 'warn', text: 'Out of date' };
    case 'failing':
      return { tone: 'bad', text: 'Backup failing' };
    case 'uncovered':
      return { tone: 'warn', text: 'Not backed up' };
    case 'skipped':
      return { tone: 'quiet', text: 'Skipped, by choice' };
    default:
      return null;
  }
}

/** Why a Move button is off, in words; null when there is somewhere to go. */
export function noMoveReason(role: StorageRole, part: StoragePart | null, targets: readonly MapDisk[], labelled: boolean): string | null {
  if (targets.length > 0) return null;
  if (!part) return role === 'files' ? 'This app keeps no files.' : 'This app keeps no app data.';
  if (role === 'files' && !labelled) return 'Yard cannot tell this app’s files from its other data.';
  return role === 'files' ? 'No other disk is set up for files.' : 'No other disk is set up for apps.';
}
