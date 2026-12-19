/**
 * @file disksPlan.ts
 * @description What the Disks step starts from for each disk: a disk with files is kept (the safe choice, never an erase by default), an empty one is formatted as ext4, and what it is for starts at Yard's suggestion (both when it has none).
 * Used by: DisksStep.
 */
import type { DiskChoice, DiskPurpose, SetupDisk } from '@/api';

export interface DiskPlan {
  choice: DiskChoice;
  fs: 'ext4' | 'xfs';
  /** What the person typed to confirm erasing. */
  confirm: string;
  /** What a kept or formatted data disk is for. */
  use: DiskPurpose[];
}

/** What a disk starts as: Yard's suggestion, or both when it has none. The system disk always keeps apps. */
export function startingUse(disk: Pick<SetupDisk, 'suggestedUse' | 'system'>): DiskPurpose[] {
  const use: DiskPurpose[] = disk.suggestedUse.length > 0 ? [...disk.suggestedUse] : ['apps', 'files'];
  return disk.system && !use.includes('apps') ? ['apps', ...use] : use;
}

/**
 * What the system disk starts as, given the choices for the others: Yard suggests it for app data alone only beside a disk that takes the files.
 * While no other disk does (all left alone, or for backups), files need it too, or apps that bring files could not be installed.
 */
export function systemStartingUse(disk: SetupDisk, plans: Readonly<Record<string, DiskPlan | undefined>>): DiskPurpose[] {
  const use = startingUse(disk);
  const filesElsewhere = Object.values(plans).some((p) => p && (p.choice === 'keep' || p.choice === 'format') && p.use.includes('files'));
  return filesElsewhere || use.includes('files') ? use : [...use, 'files'];
}

/** The disk was part of a RAID array or LVM group from another system: erasing releases it first. */
export function hasRelease(disk: Pick<SetupDisk, 'release'>): boolean {
  return Boolean(disk.release && disk.release.arrays.length + disk.release.groups.length > 0);
}

export function diskPlan(disk: SetupDisk): DiskPlan {
  // Nothing is formatted unless the person chooses it: a disk with files starts as kept, an empty one as left alone.
  // A storage set from another system, or anything that blocks an erase, leaves nothing Yard can keep, so it too starts as left alone.
  return { choice: disk.hasData && !disk.release ? 'keep' : 'ignore', fs: 'ext4', confirm: '', use: startingUse(disk) };
}

/** The Files disk with the most free space among the disks that will hold data: the apps step offers it as where apps keep their files. */
export function filesDisks(holders: readonly SetupDisk[], plans: Readonly<Record<string, DiskPlan | undefined>>): SetupDisk[] {
  return holders.filter((d) => plans[d.id]?.use.includes('files')).sort((a, b) => b.freeBytes - a.freeBytes);
}
