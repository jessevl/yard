/**
 * @file movesApi.ts
 * @description Mass data moves between disks (contract: docs/api/moves.md): plan, start, list, pause, resume, cancel, the two steps that remove the old copy, and browse for the folders of a disk. Sizes are bytes, times seconds or RFC 3339. A move is stored on the `moves` collection and pushed whole on the `moves` realtime topic.
 * Used by: the moves store, the Storage screens, the app panel's Data section and the wizard's Bring data in step, through `@/api`.
 */
import { pb } from './client';

export type MoveKind = 'copy-in' | 'folder' | 'app-files' | 'app-state';
type MoveState = 'planned' | 'queued' | 'running' | 'paused' | 'verifying' | 'switching' | 'done' | 'failed' | 'cancelled';
export type MovePhase = 'prepare' | 'copy' | 'copy-again' | 'stop-app' | 'last-pass' | 'verify' | 'switch' | 'finish' | 'done';

interface MoveOptions {
  verifyChecksum: boolean;
  lowPriority: boolean;
  newFolder?: string;
}

interface MovePlanItem {
  source: string;
  dest: string;
  files: number;
  bytes: number;
  conflicts: number;
  totalBytes: number;
}

interface MovePlanDisk {
  serial: string;
  name: string;
  kind: string;
  size: number;
  freeBefore: number;
  freeAfter: number;
  freeAfterRemoval: number;
  role: 'source' | 'destination';
  fits: boolean;
}

/** One mount of an app that a folder move changes: its host folder `from` becomes `to`. */
interface MoveRepointMount {
  service: string;
  target: string;
  from: string;
  to: string;
}

/** An app a folder move stops, points at the new place and checks. */
export interface MoveRepoint {
  /** The app's slug. */
  app: string;
  name: string;
  mounts: MoveRepointMount[];
}

/** The folder whose move is the safe way to move files that other apps use too. */
export interface MoveUseFolder {
  id: string;
  name: string;
}

export interface MovePlan {
  items: MovePlanItem[];
  files: number;
  bytes: number;
  conflicts: number;
  totalBytes: number;
  disks: MovePlanDisk[];
  estimateSeconds: number;
  appStops: string[];
  /** Apps a folder move points at the new place; empty for the other kinds. */
  repoints?: MoveRepoint[];
  /** Set when the files are used by more than the app: move this folder instead. */
  useFolder?: MoveUseFolder;
  confirmName: string;
  problems: string[];
  /** Old copies of earlier moves this move lands on and brings up to date. */
  reuses?: MoveReuse[];
  /** Plain sentences to read before starting, such as an app that has no files folder yet. */
  notes?: string[];
  /** The host has no rsync; `problems` says so and the page offers to install it. */
  rsyncMissing?: boolean;
  ok: boolean;
  expires: string;
}

interface MoveProgress {
  bytes: number;
  rate: number;
  percent: number;
  files: number;
  etaSeconds: number;
  updatedAt: string;
}

interface MoveDifference {
  path: string;
  flags: string;
  kind: 'missing' | 'content' | 'metadata' | 'link';
}

export interface MoveReuse {
  path: string;
  moveId: string;
  date: string;
  message: string;
}

interface MoveReport {
  copiedBytes: number;
  copiedFiles: number;
  verified: boolean;
  verifyMode?: 'checksum' | 'size-and-time';
  differences: MoveDifference[];
  differenceCount: number;
  repairing?: boolean;
  warnings: string[];
  seconds: number;
  averageRate: number;
  appStopped?: boolean;
  switchedAt?: string;
  rolledBack?: boolean;
  sourceRemoved: boolean;
  removing?: boolean;
  /** A later move took this old copy back into use: it is live data, not an old copy. */
  /** The source never appeared, so nothing was left behind and there is no old copy. */
  noOldCopy?: boolean;
  sourceReused?: boolean;
  reusedBy?: string;
  reusedAt?: string;
  removeError?: string;
  freedBytes?: number;
}

export interface Move {
  id: string;
  kind: MoveKind;
  sources: string[];
  destination: string;
  sourceDisk: string;
  destDisk: string;
  app: string;
  folder: string;
  options: MoveOptions;
  plan: MovePlan | null;
  state: MoveState;
  phase: MovePhase | '';
  progress: MoveProgress | null;
  report: MoveReport | null;
  error: string;
  unit: string;
  actor: string;
  created: string;
  started: string | null;
  finished: string | null;
  pairs: { src: string; dst: string }[];
}

/** The body of POST /moves/plan. */
export interface MoveRequest {
  kind: MoveKind;
  sources?: string[];
  destFolder?: string;
  subpath?: string;
  destDisk?: string;
  destPath?: string;
  folder?: string;
  app?: string;
  options?: Partial<MoveOptions>;
}

export interface BrowseFolder {
  name: string;
  /** Files and folders directly inside; not a size. */
  entries: number;
}

interface BrowseListing {
  disk: string;
  path: string;
  folders: BrowseFolder[];
  truncated: boolean;
}

const BASE = '/api/yard/moves';

export function listMoves(): Promise<Move[]> {
  return pb.send<Move[]>(BASE, { method: 'GET' });
}

/** Runs the dry run and records a planned move; a plan with problems is still returned (`plan.ok` false). */
export function planMove(request: MoveRequest): Promise<Move> {
  return pb.send<Move>(`${BASE}/plan`, { method: 'POST', body: request });
}

/** Starts a planned move: it is queued and runs when its disks are free. */
export function startMove(planId: string): Promise<Move> {
  return pb.send<Move>(BASE, { method: 'POST', body: { plan: planId } });
}

export function pauseMove(id: string): Promise<Move> {
  return pb.send<Move>(`${BASE}/${encodeURIComponent(id)}/pause`, { method: 'POST' });
}

/** Continues a paused move, or copies again the files a failed check listed. */
export function resumeMove(id: string): Promise<Move> {
  return pb.send<Move>(`${BASE}/${encodeURIComponent(id)}/resume`, { method: 'POST' });
}

export function cancelMove(id: string): Promise<Move> {
  return pb.send<Move>(`${BASE}/${encodeURIComponent(id)}/cancel`, { method: 'POST' });
}

/** Checks the typed name and returns the token that removal needs. */
export function confirmRemoveSource(id: string, name: string): Promise<{ token: string; expires: string }> {
  return pb.send(`${BASE}/${encodeURIComponent(id)}/remove-source/confirmation`, { method: 'POST', body: { name } });
}

export function removeSource(id: string, token: string): Promise<Move> {
  return pb.send<Move>(`${BASE}/${encodeURIComponent(id)}/remove-source`, { method: 'POST', body: { confirm: token } });
}

/** Installs rsync on the host with apt, as a job; follow it with the job id. */
export function installRsync(): Promise<{ jobId: string }> {
  return pb.send(`${BASE}/rsync/install`, { method: 'POST' });
}

/** The child folders of a path on a mounted disk (by serial), for choosing what to copy in. */
export function browseDisk(disk: string, path = ''): Promise<BrowseListing> {
  return pb.send<BrowseListing>(`${BASE}/browse`, { method: 'GET', query: { disk, path } });
}
