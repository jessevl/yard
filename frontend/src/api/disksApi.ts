/**
 * @file disksApi.ts
 * @description What the wizard's Disks step needs from the disks API, as one small interface (`DisksClient`), and its implementation on the real disks and folders endpoints (docs/api/disks.md, docs/api/folders.md, through storageApi). The step never calls the network itself: it asks `disksClient`, so tests supply their own. Disks are addressed by serial number; "format" first asks for the erase confirmation token with what the person typed, then starts the setup job and waits for it; "keep" and "backup" on a disk that holds a filesystem mount it as it is and never erase.
 * Used by: the wizard's Disks step, through `@/api`.
 */
import { ClientResponseError } from 'pocketbase';
import { friendlyDiskName } from '@/lib/diskName';
import { getJob, isFinished } from './jobsApi';
import {
  getDisk, ignoreDisk, listDisks, requestEraseToken, setupDisk,
  setDiskUse, type Disk, type DiskDetail, type DiskPurpose, type DiskRelease, type DiskList, type SetupRequest,
} from './storageApi';

/** One disk as the step lists it. */
export interface SetupDisk {
  /** What the API addresses the disk by: its serial number. */
  id: string;
  /** Label or model shown to people ("data2", "Seagate Barracuda"). */
  name: string;
  model: string;
  sizeBytes: number;
  /** The disk holds a filesystem with files: keeping it is the safe choice, formatting needs a typed confirmation. */
  hasData: boolean;
  fs: string;
  mountPoint: string;
  /** The system disk is listed for context and cannot be chosen. */
  system: boolean;
  /** What the disk is for now (system disk: apps, maybe files). */
  use: DiskPurpose[];
  /** What Yard suggests: apps, files or both; empty when it has no opinion or suggests only backups. */
  suggestedUse: DiskPurpose[];
  /** One plain sentence on why Yard suggests that use ("Fast. Best for app databases."); empty when none. */
  useHint?: string;
  /** A storage set from another system on the disk, or what blocks erasing it; null when neither applies. */
  release?: DiskRelease | null;
  /** Free bytes: what is left on a disk that is mounted, its size otherwise. */
  freeBytes: number;
}

/** What to do with a disk. */
export type DiskChoice = 'keep' | 'format' | 'backup' | 'ignore';

export interface ApplyOptions {
  fs?: 'ext4' | 'xfs';
  /** The text the person typed to confirm erasing ("erase"); only sent with `format`. */
  confirm?: string;
  /** What a disk kept or formatted as data is for; both when omitted. */
  use?: DiskPurpose[];
}

export interface DisksClient {
  /** The disks, or null when this server has no disks API. */
  list(): Promise<SetupDisk[] | null>;
  apply(diskId: string, choice: DiskChoice, options?: ApplyOptions): Promise<void>;
  /** Changes what a disk that is already set up (the system disk) is for. */
  setUse(diskId: string, use: DiskPurpose[]): Promise<void>;
}

/** The calls the client makes; storageApi in production, a stub in tests. */
export interface DiskCalls {
  listDisks(): Promise<DiskList>;
  getDisk(serial: string): Promise<DiskDetail>;
  requestEraseToken(serial: string, typed: string): Promise<{ token: string }>;
  setupDisk(serial: string, request: SetupRequest): Promise<{ jobId: string }>;
  ignoreDisk(serial: string, ignore: boolean): Promise<void>;
  setDiskUse(serial: string, use: DiskPurpose[]): Promise<unknown>;
  /** Resolves when the job has succeeded; rejects with its error otherwise. */
  waitForJob(id: string): Promise<void>;
}

function missing(error: unknown): boolean {
  return error instanceof ClientResponseError && error.status === 404;
}

function toSetupDisk(d: Disk): SetupDisk {
  return {
    id: d.serial,
    name: friendlyDiskName(d),
    model: d.model,
    sizeBytes: d.size,
    hasData: d.hasData,
    fs: d.fs || d.partitions.find((p) => p.fs)?.fs || '',
    mountPoint: d.mount,
    system: d.role === 'system',
    use: d.use,
    suggestedUse: d.suggestedUse.filter((u): u is DiskPurpose => u === 'apps' || u === 'files'),
    useHint: d.useHint ?? '',
    release: d.release ?? null,
    freeBytes: d.usage ? Math.max(0, d.usage.size - d.usage.used) : d.size,
  };
}

/** The first free "data1", "data2"... (or "backup1"...) among the disk names that exist. */
export function freeName(prefix: string, taken: readonly string[]): string {
  for (let n = 1; ; n++) {
    if (!taken.includes(`${prefix}${n}`)) return `${prefix}${n}`;
  }
}

export function createDisksClient(calls: DiskCalls): DisksClient {
  return {
    async list() {
      try {
        const answer = await calls.listDisks();
        // The system disk for context, and the disks nobody has decided about. A disk that is already set up is
        // managed on the Storage page.
        return answer.disks.filter((d) => d.role === 'system' || (d.new && d.attached)).map(toSetupDisk);
      } catch (error) {
        if (missing(error)) return null;
        throw error;
      }
    },

    async apply(serial, choice, options = {}) {
      if (choice === 'ignore') {
        await calls.ignoreDisk(serial, true);
        return;
      }
      const [detail, all] = await Promise.all([calls.getDisk(serial), calls.listDisks()]);
      const role = choice === 'backup' ? 'backup' : 'data';
      const name = freeName(role, all.disks.map((d) => d.name));
      const partition = detail.partitions.find((p) => p.usable);

      let request: SetupRequest;
      if (choice === 'format' || (choice === 'backup' && !partition && !detail.hasData)) {
        // Erasing: the typed word goes to the server, which hands back a token for this disk only.
        const { token } = await calls.requestEraseToken(serial, choice === 'format' ? (options.confirm ?? '') : '');
        request = { mode: 'format', name, fs: options.fs ?? 'ext4', role, confirm: token };
      } else if (partition) {
        // Keep the files: mount the filesystem as it is.
        request = { mode: detail.mounted ? 'keep' : 'mount', name, role, partition: partition.path };
      } else {
        throw new Error('Yard cannot use this disk as it is. Choose Format it, or leave it alone.');
      }
      if (role === 'data' && options.use && options.use.length > 0) request.use = options.use;
      const { jobId } = await calls.setupDisk(serial, request);
      await calls.waitForJob(jobId);
    },

    async setUse(serial, use) {
      await calls.setDiskUse(serial, use);
    },
  };
}

/** Polls a job until it ends. */
async function waitForJob(id: string): Promise<void> {
  for (;;) {
    const job = await getJob(id);
    if (isFinished(job)) {
      if (job.status === 'succeeded') return;
      throw new Error(job.error || job.message || 'Setting up the disk did not finish.');
    }
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
}

/** The client for the server's real disks endpoints. */
const httpDisksClient: DisksClient = createDisksClient({
  listDisks, getDisk, requestEraseToken, setupDisk, ignoreDisk, setDiskUse, waitForJob,
});

let current: DisksClient = httpDisksClient;

/** The client the wizard uses. */
export function disksClient(): DisksClient {
  return current;
}

/** Replaces the client (tests). */
export function setDisksClient(client: DisksClient): void {
  current = client;
}
