/**
 * @file bringPlan.ts
 * @description What the Bring data in step offers and asks of the moves API: which disks hold files to bring (kept with files and mounted), which Files disk receives them, and the copy-in request for one folder and one destination choice ("a new folder", "for Drift", "the media library"). Pure, so the choices are tested without a screen.
 * Used by: BringStep.
 */
import type { MoveRequest, SetupDisk } from '@/api';

export type Destination = 'folder' | 'drift' | 'media';

export const DESTINATIONS: readonly { value: Destination; label: string }[] = [
  { value: 'folder', label: 'to a new folder' },
  { value: 'drift', label: 'for Drift' },
  { value: 'media', label: 'to the media library' },
];

/** Disks that were kept with files and are mounted: what can be brought in. The system disk is not a place to copy files from. */
export function sourceDisks(disks: readonly SetupDisk[]): SetupDisk[] {
  return disks.filter((d) => !d.system && d.hasData && d.mountPoint !== '');
}

/** The Files disk with the most free space other than the source: where everything lands. */
export function receivingDisk(disks: readonly SetupDisk[], source: SetupDisk): SetupDisk | null {
  return (
    disks
      .filter((d) => d.id !== source.id && d.mountPoint !== '' && d.use.includes('files'))
      .sort((a, b) => b.freeBytes - a.freeBytes)[0] ?? null
  );
}

/** The name of the folder Yard registers at the destination. */
export function folderName(folder: string, destination: Destination): string {
  if (destination === 'drift') return `${folder} for Drift`;
  if (destination === 'media') return 'Media';
  return folder;
}

/** A copy-in of one top-level folder of the source disk into a folder on the receiving disk. Under `srv/` on the system disk, at the disk's top elsewhere. */
export function copyInRequest(source: SetupDisk, folder: string, destination: Destination, target: SetupDisk): MoveRequest {
  const name = folderName(folder, destination);
  const mount = source.mountPoint.replace(/\/+$/, '');
  return {
    kind: 'copy-in',
    sources: [`${mount}/${folder}`],
    destDisk: target.id,
    destPath: target.system ? `srv/${name}` : name,
    // The media library is one folder that every media choice copies into; the others make a folder of their own.
    options: { newFolder: name, verifyChecksum: true, lowPriority: true },
  };
}
