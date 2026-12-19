/**
 * @file diskText.ts
 * @description The words and numbers of the Disks screen: a disk's status chip, "3.1 years on", the schedule in plain English and the next free name for a new disk.
 * Used by: the Disks screen, the disk panel and the setup dialog.
 */
import type { Disk, Schedule } from '@/api';
import { friendlyDiskName } from '@/lib/diskName';
import { formatBytes } from '@/lib/format';
import { diskHealthStatus, type Status } from '@/ui/status';

export function diskStatus(disk: Disk): Status {
  if (disk.new) return { tone: 'info', icon: 'dot', label: 'New' };
  if (!disk.attached) return { tone: 'neutral', icon: 'dot', label: 'Not attached' };
  if (disk.ejected) return { tone: 'neutral', icon: 'dot', label: 'Ejected' };
  if (!disk.mounted && disk.role !== 'ignored') return { tone: 'neutral', icon: 'dot', label: 'Not ready' };
  return diskHealthStatus(disk.health);
}

/** What the card calls a disk: its name, or its model while it has none. */
export function diskTitle(disk: Disk): string {
  return friendlyDiskName(disk);
}

const HOURS_PER_YEAR = 8766;

/** "3.1 years on", "40 days on", "5 hours on". */
export function poweredOn(hours: number): string {
  if (hours >= HOURS_PER_YEAR) {
    const years = hours / HOURS_PER_YEAR;
    return `${years.toFixed(1)} years on`;
  }
  if (hours >= 48) return `${Math.round(hours / 24)} days on`;
  return `${hours} hours on`;
}

export const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'] as const;

const clock = (hour: number) => `${String(hour).padStart(2, '0')}:00`;

export function shortScheduleText(s: Schedule['short']): string {
  return s.enabled ? `${WEEKDAYS[s.weekday] ?? 'Sunday'} at ${clock(s.hour)}` : 'Off';
}

export function longScheduleText(s: Schedule['long']): string {
  if (!s.enabled) return 'Off';
  const suffix = s.day % 10 === 1 && s.day !== 11 ? 'st' : s.day % 10 === 2 && s.day !== 12 ? 'nd' : s.day % 10 === 3 && s.day !== 13 ? 'rd' : 'th';
  return `The ${s.day}${suffix} at ${clock(s.hour)}`;
}

/** The first name data1, data2… that no disk has. */
export function nextName(disks: readonly Disk[], prefix = 'data'): string {
  const taken = new Set(disks.map((d) => d.name));
  for (let n = 1; ; n++) if (!taken.has(`${prefix}${n}`)) return `${prefix}${n}`;
}

/** The part of a disk name that is checked on the server too: 1–12 lower-case letters, digits or dashes, starting with a letter. */
export function nameProblem(name: string): string | null {
  return /^[a-z][a-z0-9-]{0,11}$/.test(name) ? null : 'Use 1 to 12 lower-case letters, digits or dashes, starting with a letter.';
}

export const DAY = 86400;

/** Growth over a folder's history points (unix seconds, bytes): "+12 GB in 30 days", "No change", or "" without enough history. */
export function growthText(points: readonly (readonly [number, number])[] | undefined): string {
  if (!points || points.length < 2) return '';
  const first = points[0];
  const last = points[points.length - 1];
  if (!first || !last) return '';
  const delta = last[1] - first[1];
  const days = Math.max(1, Math.round((last[0] - first[0]) / DAY));
  const span = days >= 28 ? '30 days' : `${days} days`;
  if (Math.abs(delta) < 1e6) return 'No change';
  return `${delta > 0 ? '+' : '−'}${formatBytes(Math.abs(delta))} in ${span}`;
}
