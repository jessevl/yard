/**
 * @file diskParts.tsx
 * @description The small disk pictures an app's storage screens share: a map disk's jar stacked by kind (the full jar when the disks list has the disk, else the filesystem jar), the chip with a small jar and the disk's name, the space pill of a map disk, and the disk's type ("NVMe", "HDD") from the disks list. Decoration beside words, never alone.
 * Used by: the app's Storage tiles, panel section and Settings card, the folder picker and the move dialog.
 */
import type { MapDisk } from '@/api';
import { DiskJar, JarPicture } from '@/pictures/jars';
import { filesystemJarModel } from '@/pictures/jars/model';
import { useDisksStore } from '@/stores/disksStore';
import { segmentsOfDisk } from '@/ui/space/kinds';
import { SpacePill } from '@/ui/space/SpacePill';
import { layersOfDisk } from './diskText';

export function MapDiskJar({ disk, size = 18 }: { disk: MapDisk; size?: number }) {
  const full = useDisksStore((s) => s.list?.disks.find((d) => d.serial === disk.serial));
  const layers = layersOfDisk(disk);
  return full ? <DiskJar disk={full} size={size} layers={layers} /> : <JarPicture model={filesystemJarModel({ used: Math.max(0, disk.bytes - disk.free), size: disk.bytes })} size={size} layers={layers} />;
}

export function DiskChip({ disk, small = false }: { disk: MapDisk; small?: boolean }) {
  return (
    <span className={`inline-flex min-w-0 flex-shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-[var(--line-2)] bg-[var(--paper)] pl-1.5 pr-2.5 font-semibold text-[var(--ink)] ${small ? 'h-[22px] text-[11.5px]' : 'h-[26px] text-[12.5px]'}`}>
      <MapDiskJar disk={disk} size={small ? 12 : 16} />
      <span className="truncate">{disk.name}</span>
    </span>
  );
}

export function DiskSpacePill({ disk }: { disk: MapDisk }) {
  return <SpacePill segments={segmentsOfDisk(disk)} total={disk.bytes} />;
}
