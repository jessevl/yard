/**
 * @file serverTotals.ts
 * @description The one sum of "this server's" disks: which disks count (set up, attached, measured; the ignored and the ejected do not), their size and use, and the kinds of space over their maps. Overview's Storage tile and Disks card and the Storage page's hero all read it, so the three never give different totals.
 * Used by: Overview, Storage.
 */
import { useEffect } from 'react';
import type { Disk, MapDisk, StorageMap } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { segmentsOfDisk, type SpaceSegment } from '@/ui/space/kinds';
import { useStorageMap } from './useStorageMap';

/** The bar's segments of a disk: from the map, else its measured use as one gray piece. */
export function segmentsFor(disk: Disk, map: MapDisk | undefined): SpaceSegment[] {
  if (map) return segmentsOfDisk(map);
  return disk.usage && disk.usage.used > 0 ? [{ kind: 'other', label: 'Used', bytes: disk.usage.used }] : [];
}

/** The disks that count in "This server": set up, attached and measured. */
export function countedDisks(disks: readonly Disk[]): Disk[] {
  return disks.filter((d) => !d.new && d.role !== 'ignored' && d.attached && d.usage !== null && d.usage.size > 0);
}

export interface ServerTotals {
  total: number;
  used: number;
  disks: number;
  segments: SpaceSegment[];
}

const KIND_SORT = ['appData', 'files', 'backups', 'other'];

/** All counted disks together: their size and use, and the kinds summed over their maps. */
export function serverTotals(disks: readonly Disk[], map: StorageMap | null): ServerTotals {
  const counted = countedDisks(disks);
  const sums = new Map<string, SpaceSegment>();
  for (const disk of counted) {
    for (const s of segmentsFor(disk, map?.disks.find((m) => m.serial === disk.serial))) {
      const have = sums.get(s.kind);
      sums.set(s.kind, have ? { ...have, bytes: have.bytes + s.bytes } : { ...s });
    }
  }
  return {
    total: counted.reduce((n, d) => n + (d.usage?.size ?? 0), 0),
    used: counted.reduce((n, d) => n + (d.usage?.used ?? 0), 0),
    disks: counted.length,
    segments: [...sums.values()].sort((a, b) => KIND_SORT.indexOf(a.kind) - KIND_SORT.indexOf(b.kind)),
  };
}


/** The totals of the loaded disks and map, or null until the disks are there. Loads the disks when nobody has. */
export function useServerTotals(): ServerTotals | null {
  const disks = useDisksStore((d) => d.list?.disks);
  useEffect(() => {
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, []);
  const { map } = useStorageMap();
  return disks ? serverTotals(disks, map) : null;
}
