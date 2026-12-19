/**
 * @file model.ts
 * @description What a disk's jar shows: how full (eighths, with a quarter-step hysteresis so a new reading does not twitch it, and the exact percent for the level colour), a crack when SMART is watching or has failed it, dashed when the disk is not attached and a dark lid while it sleeps. It reads only fields the disks list already carries, so drawing a jar never wakes a disk. Also the words that go under a jar in the page.
 * Used by: pictures/jars (the SVG and its box), features/storage/DisksPage, features/overview/OverviewCards.
 */
import type { Disk, Filesystem } from '@/api';
import { formatBytes } from '@/lib/format';
import { fillStep } from '@/pictures/kit/steps';
import { diskHealthStatus } from '@/ui/status';

export interface JarModel {
  /** Fill, in eighths (0..1). */
  level: number;
  /** How full, exactly (0..100): the level colour switches at 80 and 90 percent, not at an eighth. */
  percent: number;
  /** SMART is watching the disk or has failed it. */
  crack: boolean;
  /** The crack is a failure, not a watch (the light is red, not orange). */
  failed: boolean;
  /** Not attached: a dashed jar. */
  offline: boolean;
  /** In standby; Yard left it asleep. */
  sleeping: boolean;
  /** Whether the jar has a lid at all (a filesystem Yard knows no disk for has none). */
  lid: boolean;
}

/** The jar of a disk. `prev` is the level last shown, so the level holds until the use has moved well past a step. */
export function jarModel(disk: Disk, prev?: number): JarModel {
  const tone = diskHealthStatus(disk.health).tone;
  const size = disk.usage?.size ?? 0;
  return {
    level: disk.usage && size > 0 ? fillStep(disk.usage.used / size, prev) : 0,
    percent: disk.usage && size > 0 ? Math.min(100, (disk.usage.used / size) * 100) : 0,
    crack: tone === 'warn' || tone === 'bad',
    failed: tone === 'bad',
    offline: !disk.attached,
    sleeping: disk.asleep,
    lid: true,
  };
}

/** The jar of a filesystem no known disk stands behind: its use only, no crack and no lid. */
export function filesystemJarModel(fs: Pick<Filesystem, 'used' | 'size'>, prev?: number): JarModel {
  return { level: fs.size > 0 ? fillStep(fs.used / fs.size, prev) : 0, percent: fs.size > 0 ? Math.min(100, (fs.used / fs.size) * 100) : 0, crack: false, failed: false, offline: false, sleeping: false, lid: false };
}

/** The line under a jar: "61% of 8 TB", "Not attached" or "Asleep" (a sleeping disk keeps its last use beside it). */
export function jarWords(disk: Disk): string {
  if (!disk.attached) return 'Not attached';
  const use = disk.usage && disk.usage.size > 0 ? `${Math.round((disk.usage.used / disk.usage.size) * 100)}% of ${formatBytes(disk.usage.size)}` : '';
  if (disk.asleep) return use ? `${use} · Asleep` : 'Asleep';
  return use || 'Not in use';
}
