/**
 * @file storageApi.ts
 * @description Disks, SMART, setting up a new disk, folders and usage (contracts: docs/api/disks.md and docs/api/folders.md). Sizes are bytes, temperatures °C, times RFC 3339. Starting a setup returns a job; its progress arrives on `jobs/<id>` (see jobsApi).
 * Used by: the disks and folders stores and the Storage screens, through `@/api`.
 */
import { pb } from './client';

type DiskRole = 'data' | 'system' | 'backup' | 'ignored' | '';
type DiskHealth = 'ok' | 'watch' | 'failed' | 'unknown';
type DiskKind = 'HDD' | 'SSD' | 'NVMe' | 'USB';

export interface DiskUsage {
  used: number;
  size: number;
}

interface Partition {
  path: string;
  fs: string;
  label: string;
  size: number;
  mountpoints: string[];
  /** Yard can mount it as it is (ext4, XFS, Btrfs). */
  usable: boolean;
}

interface Finding {
  kind: string;
  level: 'watch' | 'failed';
  title: string;
  advice: string;
}

/** A disk's self-test slots and when each runs next (null when switched off). */
export interface TestPlan {
  short: { enabled: boolean; weekday: number; hour: number };
  long: { enabled: boolean; day: number; hour: number };
  nextShort: string | null;
  nextLong: string | null;
}

/** What a system or data disk is for: apps (databases, app state) or files (media, downloads, documents). */
export type DiskPurpose = 'apps' | 'files';
type SuggestedUse = DiskPurpose | 'backup';

export interface Disk {
  id: string;
  serial: string;
  name: string;
  model: string;
  path: string;
  kind: DiskKind;
  size: number;
  role: DiskRole;
  /** What a system or data disk is for; empty for other disks. */
  use: DiskPurpose[];
  /** /srv/yard/apps is a bind of a folder on this disk, so the apps' state lives here. */
  appsBound?: boolean;
  /** What Yard suggests from what it sees: apps, files, both, or ['backup']; empty for a disk that is not attached. */
  suggestedUse: SuggestedUse[];
  /** One plain sentence explaining the suggestion. */
  useHint: string;
  mount: string;
  fs: string;
  uuid: string;
  attached: boolean;
  mounted: boolean;
  new: boolean;
  hasData: boolean;
  ejected: boolean;
  managed: boolean;
  usage: DiskUsage | null;
  partitions: Partition[];
  lastSeen: string | null;
  job: string;
  health: DiskHealth;
  findings: Finding[];
  smartSupported: boolean;
  temperature: number | null;
  powerOnHours: number;
  /** Share of the rated writes used (SSD and NVMe); -1 when unknown. */
  wearUsed: number;
  testRunning: boolean;
  /** The disk is in standby; Yard left it asleep (the lid on its jar is dark). */
  asleep: boolean;
  /** The disk's own self-test schedule and next runs; null for an unrecorded or ignored disk. */
  tests: TestPlan | null;
  /** A storage set from another system on the disk (RAID arrays, LVM groups), or what blocks an erase; null when neither applies. */
  release?: DiskRelease | null;
}

/** What erasing a disk releases first, and what stands in the way. Null on a disk with neither. */
export interface DiskRelease {
  /** RAID arrays on the disk, by name (md126). */
  arrays: string[];
  /** LVM groups on the disk or on those arrays. */
  groups: string[];
  /** The size of what the groups hold. */
  groupBytes: number;
  /** Why the disk cannot be erased now, in plain words; empty when it can. */
  blocker: string;
}

interface DiskSummary {
  used: number;
  size: number;
  disks: number;
  new: number;
}

export interface DiskList {
  disks: Disk[];
  summary: DiskSummary;
  /** smartmontools is not installed on the host. */
  smartMissing: boolean;
  checkedAt: string;
}

interface SelfTest {
  type: string;
  result: string;
  passed: boolean;
  lifetimeHours: number;
}

interface SmartReport {
  supported: boolean;
  passed: boolean;
  reallocated: number;
  pending: number;
  uncorrectable: number;
  crc: number;
  wearUsed: number;
  testRunning: boolean;
  testRemaining: number;
  tests: SelfTest[];
  problems?: string[];
  /** The disk is in standby: these numbers are from its last reading, and Yard left it asleep. */
  asleep?: boolean;
}

interface Watched {
  at: string;
  reallocated: number;
  pending: number;
  uncorrectable: number;
  crc: number;
  wearUsed: number;
}

export interface Schedule {
  short: { enabled: boolean; weekday: number; hour: number };
  long: { enabled: boolean; day: number; hour: number };
  lastShort: string;
  lastLong: string;
}

interface Use {
  id?: string;
  name: string;
  path?: string;
}

export interface DiskDetail extends Disk {
  smart: SmartReport | null;
  baseline: { base: Watched; history: Watched[] } | null;
  schedule: Schedule | null;
  folders: Use[];
  apps: Use[];
  appsKnown: boolean;
}

export type SetupMode = 'format' | 'mount' | 'keep';

export interface SetupRequest {
  mode: SetupMode;
  name: string;
  fs?: 'ext4' | 'xfs';
  role?: 'data' | 'backup';
  /** Only with role data: a non-empty subset of apps and files; both when omitted. */
  use?: DiskPurpose[];
  partition?: string;
  confirm?: string;
}

const enc = encodeURIComponent;
const base = (serial: string) => `/api/yard/disks/${enc(serial)}`;

export function listDisks(): Promise<DiskList> {
  return pb.send<DiskList>('/api/yard/disks', { method: 'GET' });
}

export function refreshDisks(): Promise<DiskList> {
  return pb.send<DiskList>('/api/yard/disks/refresh', { method: 'POST' });
}

export function getDisk(serial: string): Promise<DiskDetail> {
  return pb.send<DiskDetail>(base(serial), { method: 'GET' });
}

/** Asks for the token that lets Yard erase this disk. A disk with data needs the person to have typed "erase". */
export function requestEraseToken(serial: string, typed: string): Promise<{ token: string; expiresAt: string }> {
  return pb.send(`${base(serial)}/erase-confirmation`, { method: 'POST', body: { typed } });
}

export function setupDisk(serial: string, request: SetupRequest): Promise<{ jobId: string }> {
  return pb.send(`${base(serial)}/setup`, { method: 'POST', body: request });
}

export function ignoreDisk(serial: string, ignore: boolean): Promise<void> {
  return pb.send(`${base(serial)}/ignore`, { method: 'POST', body: { ignore } });
}

/** Changes what a system or data disk is for. Rejects with 409 naming the apps that keep files on a disk that would lose that use. */
/** The disk after a change of use, with what happened to the Apps bind (bound, unbound, or pending when apps are installed and nothing was rebound) and the sentence to show. */
export interface UseAnswer extends Disk {
  appsBind?: 'bound' | 'unbound' | 'pending';
  note?: string;
}

export function setDiskUse(serial: string, use: DiskPurpose[]): Promise<UseAnswer> {
  return pb.send(`${base(serial)}/use`, { method: 'PUT', body: { use } });
}

export function mountDisk(serial: string): Promise<void> {
  return pb.send(`${base(serial)}/mount`, { method: 'POST' });
}

export function ejectDisk(serial: string): Promise<void> {
  return pb.send(`${base(serial)}/eject`, { method: 'POST' });
}

export function forgetDisk(serial: string): Promise<void> {
  return pb.send(base(serial), { method: 'DELETE' });
}

export function startSelfTest(serial: string, kind: 'short' | 'long'): Promise<void> {
  return pb.send(`${base(serial)}/test`, { method: 'POST', body: { kind } });
}

export function saveSchedule(serial: string, schedule: Pick<Schedule, 'short' | 'long'>): Promise<Schedule> {
  return pb.send(`${base(serial)}/schedule`, { method: 'PUT', body: schedule });
}

export function installSmartmontools(): Promise<{ jobId: string }> {
  return pb.send('/api/yard/disks/smart/install', { method: 'POST' });
}

export interface Folder {
  id: string;
  name: string;
  disk: string;
  diskName: string;
  path: string;
  abs: string;
  available: boolean;
  bytes: number | null;
  measuredAt: string | null;
  /** Why `bytes` is null; absent while the disk is not mounted. */
  state?: SizeState;
  /** Why the last measurement failed. */
  error?: string;
  apps: string[];
}

/** How a size stands: measured, in a run now (measuring), waiting for one (pending), or the last try failed. */
export type SizeState = 'measured' | 'measuring' | 'pending' | 'failed';

export interface UsagePlace {
  path: string;
  bytes: number | null;
  state: SizeState;
  error?: string;
  /** A bind the app's yard.files label names. */
  files?: boolean;
  /** A folder the app owns inside a files bind that other apps share (its yard.files.owned label). */
  owned?: boolean;
}

export interface FolderInput {
  name: string;
  disk: string;
  path: string;
}

export interface AppUsage {
  slug: string;
  name: string;
  bytes: number;
  paths: string[];
  places?: UsagePlace[];
  measured: boolean;
}

interface DiskUse {
  id: string;
  name: string;
  mount: string;
  used: number;
  size: number;
}

export interface UsageView {
  disks: DiskUse[];
  folders: Folder[];
  apps: AppUsage[];
  appsKnown: boolean;
  measuring: boolean;
}

export function listFolders(): Promise<Folder[]> {
  return pb.send<Folder[]>('/api/yard/folders', { method: 'GET' });
}

export function createFolder(input: FolderInput): Promise<Folder> {
  return pb.send<Folder>('/api/yard/folders', { method: 'POST', body: input });
}

export function renameFolder(id: string, name: string): Promise<Folder> {
  return pb.send<Folder>(`/api/yard/folders/${enc(id)}`, { method: 'PUT', body: { name } });
}

export function deleteFolder(id: string): Promise<void> {
  return pb.send(`/api/yard/folders/${enc(id)}`, { method: 'DELETE' });
}

/** A folder's size over time: unix seconds and bytes. */
export function getFolderHistory(id: string, range: '30d' | '1y'): Promise<{ range: string; points: [number, number][] }> {
  return pb.send(`/api/yard/folders/${enc(id)}/history`, { method: 'GET', query: { range } });
}

export function getUsage(): Promise<UsageView> {
  return pb.send<UsageView>('/api/yard/storage/usage', { method: 'GET' });
}

export function measureUsage(): Promise<{ measuring: boolean }> {
  return pb.send('/api/yard/storage/usage/measure', { method: 'POST' });
}

export type BackupState = 'covered' | 'stale' | 'failing' | 'uncovered' | 'skipped' | 'none';
type PartKind = 'share' | 'folder' | 'app' | 'other';

/** One thing on a disk and whether it is safe (docs/api/storage-map.md). */
export interface MapPart {
  kind: PartKind;
  /** On an app part: its state ("data") or its bulk files ("files"). Absent on older backends and on other parts. */
  role?: 'data' | 'files';
  ref: string;
  label: string;
  apps: string[];
  path: string;
  /** Null while not yet measured. */
  bytes: number | null;
  /** Present only while bytes is null. */
  state?: SizeState;
  error?: string;
  /** On an app part that is the app's own piece of a Yard folder other apps share: the folder. Its bytes are part of the folder's, so no total counts it twice. */
  inFolder?: { id: string; name: string };
  backup: { state: BackupState; jobs: string[]; last: string | null };
}

export interface MapDisk {
  serial: string;
  name: string;
  role: DiskRole;
  use: DiskPurpose[];
  bytes: number;
  free: number;
  attached: boolean;
  mounted: boolean;
  parts: MapPart[];
  /** One plain sentence: what comes back from a backup and what is lost if this disk fails. */
  ifLost: string;
}

export interface StorageMap {
  disks: MapDisk[];
  summary: { sentence: string; worst: 'covered' | 'stale' | 'failing' | 'uncovered' };
}

/** What is on each disk and whether it is backed up. */
export function getStorageMap(): Promise<StorageMap> {
  return pb.send<StorageMap>('/api/yard/storage/map', { method: 'GET' });
}
