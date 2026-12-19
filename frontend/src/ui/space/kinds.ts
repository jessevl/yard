/**
 * @file kinds.ts
 * @description The kinds of space on a disk and how a storage-map disk splits into them: files in the level colour, app data a deeper shade of it, backups gray, everything else a pale gray. Colours are CSS (styles/space.css, classes `sp-k-<kind>`), so the level colour (`--lv`: coral, orange from 80% full, red over 90%) and the dark theme follow the ancestor's `data-level`.
 * Used by: the space parts in this folder, pictures/jars and the Disks and Overview screens.
 */
import type { MapDisk } from '@/api';
import type { BarSegment } from '@frameer/components/ui/SegmentBar';
import { appPartRole } from '@/lib/storageMapText';
import { meterLevel, type MeterLevel } from '@/ui/meterLevel';

export type SpaceKind = 'appData' | 'files' | 'backups' | 'other';

export interface SpaceSegment {
  kind: SpaceKind;
  label: string;
  bytes: number;
}

/** The order the kinds are drawn in, left to right in a bar. */
export const KIND_ORDER: readonly SpaceKind[] = ['appData', 'files', 'backups', 'other'];

export const KIND_LABEL: Record<Exclude<SpaceKind, 'other'>, string> = { appData: 'App data', files: 'Files', backups: 'Backups' };

/** The CSS colour of a kind, for the bar and the dots. `--lv` follows the nearest ancestor's data-level; `--sp-other` is in space.css. The legend, tag and jar get the same colours from the `sp-k-` classes. */
export const KIND_COLOR: Record<SpaceKind, string> = {
  files: 'var(--lv)',
  appData: 'color-mix(in srgb, var(--lv) 70%, var(--ink))',
  backups: 'var(--hue-gray-stroke)',
  other: 'var(--sp-other)',
};

/** A segment as the generic bar and dots take it: the kind's colour and bytes as the value. */
export function barSegmentOf(s: SpaceSegment): BarSegment & { segment: SpaceSegment } {
  return { id: s.kind, label: s.label, value: s.bytes, color: KIND_COLOR[s.kind], segment: s };
}

/** The class that sets `--k`, the colour of a kind. */
export function kindClass(kind: SpaceKind): string {
  return `sp-k-${kind}`;
}

/** The label of the "other" kind: the system disk also holds Ubuntu and Docker. */
export function otherLabel(system: boolean): string {
  return system ? 'Ubuntu, Docker and other' : 'Other';
}

/** The level of a disk by how full it is; 0 total is normal. */
export function spaceLevel(used: number, total: number): MeterLevel {
  return meterLevel(total > 0 ? (used / total) * 100 : 0);
}

/** Total of the segments' bytes. */
export function usedBytes(segments: readonly SpaceSegment[]): number {
  return segments.reduce((sum, s) => sum + s.bytes, 0);
}

/** A disk's parts folded into the four kinds. A backup disk is all backups for its used bytes; an unmeasured part counts 0. */
export function segmentsOfDisk(disk: MapDisk): SpaceSegment[] {
  if (disk.role === 'backup') {
    const used = Math.max(0, disk.bytes - disk.free);
    return used > 0 ? [{ kind: 'backups', label: KIND_LABEL.backups, bytes: used }] : [];
  }
  const sums: Record<SpaceKind, number> = { appData: 0, files: 0, backups: 0, other: 0 };
  for (const part of disk.parts) {
    if (part.inFolder) continue; // its bytes are in the folder's already
    const bytes = part.bytes ?? 0;
    if (part.kind === 'app') sums[appPartRole(part, disk) === 'files' ? 'files' : 'appData'] += bytes;
    else if (part.kind === 'other') sums.other += bytes;
    else sums.files += bytes;
  }
  return KIND_ORDER.filter((kind) => sums[kind] > 0).map((kind) => ({
    kind,
    label: kind === 'other' ? otherLabel(disk.role === 'system') : KIND_LABEL[kind],
    bytes: sums[kind],
  }));
}
