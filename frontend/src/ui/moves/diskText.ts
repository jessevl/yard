/**
 * @file diskText.ts
 * @description What the small disk pictures read: the jar's layers of a map disk (each kind's share of the whole disk) and the disk's type ("NVMe", "HDD") from the disks list.
 * Used by: diskParts and the app's Storage screens.
 */
import type { MapDisk } from '@/api';
import type { JarLayer } from '@/pictures/jars';
import { useDisksStore } from '@/stores/disksStore';
import { segmentsOfDisk } from '@/ui/space/kinds';

/** What the jar shows: each kind's share of the whole disk. */
export function layersOfDisk(disk: MapDisk): JarLayer[] {
  return segmentsOfDisk(disk).map((s) => ({ kind: s.kind, percent: disk.bytes > 0 ? (s.bytes / disk.bytes) * 100 : 0 }));
}

/** The disk's type as the disks list names it ("NVMe", "HDD"); empty while the list is not loaded. */
export function useDiskKind(serial: string | undefined): string {
  return useDisksStore((s) => s.list?.disks.find((d) => d.serial === serial)?.kind ?? '');
}
