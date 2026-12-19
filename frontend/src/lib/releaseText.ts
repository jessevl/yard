/**
 * @file releaseText.ts
 * @description The plain words about a disk that was part of a storage set from another system (RAID arrays, LVM groups): the sentence the erase confirmation shows and the short line the disk card shows. Never says mount, volume or bind.
 * Used by: the Storage page's setup dialog and new-disk banner, the wizard's Disks step.
 */
import { formatBytes } from '@/lib/format';

/** The parts of the API's release field the words need. */
export interface ReleaseFacts {
  arrays: readonly string[];
  groups: readonly string[];
  groupBytes: number;
}

/** "3 RAID arrays, 1 LVM group with 7.3 TB"; empty when there is nothing to release. */
export function releaseParts(r: ReleaseFacts): string {
  const parts: string[] = [];
  if (r.arrays.length > 0) parts.push(`${r.arrays.length} RAID ${r.arrays.length === 1 ? 'array' : 'arrays'}`);
  if (r.groups.length > 0) parts.push(`${r.groups.length} LVM ${r.groups.length === 1 ? 'group' : 'groups'}${r.groupBytes > 0 ? ` with ${formatBytes(r.groupBytes)}` : ''}`);
  return parts.join(', ');
}

/** The sentence the erase confirmation shows when the disk holds such a set. */
export function releaseSentence(r: ReleaseFacts): string {
  return `This disk was part of a storage set from another system (${releaseParts(r)}). Erasing removes them too.`;
}

/** The short line for the disk card and the first-run list. */
export function releaseLine(r: ReleaseFacts): string {
  return `Part of a storage set from another system (${releaseParts(r)}). Yard can erase it and set it up.`;
}
