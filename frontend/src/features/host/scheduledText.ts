/**
 * @file scheduledText.ts
 * @description The single list of everything Yard does on a timer: host updates, the scheduled restart, each backup job and the standing daily and per-disk checks. Pure: it takes what the stores already read and returns rows with the words for when, the next run and the page where each one is edited.
 * Used by: the Scheduled tasks page.
 */
import type { BackupJob, Disk, HostUpdateSettings, PowerSchedule } from '@/api';
import { scheduleText } from '@/lib/backupText';

export interface ScheduledRow {
  id: string;
  group: 'Host' | 'Backups' | 'Always on';
  name: string;
  /** "Every day 03:30", or "Off". */
  when: string;
  /** An ISO time when the server says when it runs next. */
  next: string;
  on: boolean;
  /** Where it is changed. */
  href: string;
}

const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

/** "Every day 04:00" or "Monday, Friday 04:00" for the scheduled restart. */
export function powerWhen(schedule: PowerSchedule): string {
  if (!schedule.enabled) return 'Off';
  const days = [...schedule.days].sort();
  return `${days.length === 0 || days.length === 7 ? 'Every day' : days.map((d) => DAYS[d] ?? '?').join(', ')} ${schedule.time}`;
}

export interface ScheduledInputs {
  updates: HostUpdateSettings | null;
  power: PowerSchedule | null;
  jobs: readonly BackupJob[];
  /** The disks the Disks page lists; each one with its own test plan gets a row. */
  disks?: readonly Disk[];
}

export function scheduledRows({ updates, power, jobs, disks = [] }: ScheduledInputs): ScheduledRow[] {
  const rows: ScheduledRow[] = [];
  if (updates) {
    const { mode, time, at } = updates.schedule;
    rows.push({ id: 'host-install', group: 'Host', name: 'Install host updates', when: mode === 'nightly' ? `Every night ${time}` : 'Off', next: '', on: mode === 'nightly', href: '/host' });
    if (at) rows.push({ id: 'host-install-once', group: 'Host', name: 'Install host updates once', when: 'One time', next: at, on: true, href: '/host' });
    rows.push({ id: 'host-unattended', group: 'Host', name: 'Automatic security updates', when: updates.unattended ? 'On, run by the server' : 'Off', next: '', on: updates.unattended, href: '/host' });
  }
  if (power) rows.push({ id: 'host-restart', group: 'Host', name: 'Restart the server', when: powerWhen(power), next: '', on: power.enabled, href: '/host/power' });
  for (const job of jobs) {
    rows.push({ id: `backup-${job.id}`, group: 'Backups', name: job.name, when: job.enabled ? scheduleText(job.schedule) : 'Off', next: job.enabled ? job.status.nextRun : '', on: job.enabled, href: '/backups' });
  }
  rows.push(...diskRows(disks));
  rows.push(
    { id: 'apps-check', group: 'Always on', name: 'Look for newer app images', when: 'Every day', next: '', on: true, href: '/updates' },
    { id: 'usage', group: 'Always on', name: 'Measure folder sizes', when: 'Every few hours', next: '', on: true, href: '/storage/usage' },
  );
  return rows;
}

const clock = (hour: number) => `${String(hour).padStart(2, '0')}:00`;

/** "Short Sunday 03:00, long day 1 at 02:00", or "Off" when both are switched off. */
function testsWhen(plan: NonNullable<Disk['tests']>): string {
  const parts: string[] = [];
  if (plan.short.enabled) parts.push(`short ${DAYS[plan.short.weekday] ?? 'Sunday'} ${clock(plan.short.hour)}`);
  if (plan.long.enabled) parts.push(`long on day ${plan.long.day} at ${clock(plan.long.hour)}`);
  const text = parts.join(', ');
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : 'Off';
}

/** One row per disk that has its own self-test schedule; one general row when no disk does (none attached yet, or still loading). */
function diskRows(disks: readonly Disk[]): ScheduledRow[] {
  const rows: ScheduledRow[] = [];
  for (const disk of disks) {
    const plan = disk.tests;
    if (!plan) continue;
    const times = [plan.nextShort, plan.nextLong].filter((t): t is string => Boolean(t)).sort((a, b) => Date.parse(a) - Date.parse(b));
    rows.push({
      id: `disk-tests-${disk.id}`,
      group: 'Always on',
      name: `Self-tests and SMART reads: ${disk.name || disk.model || disk.serial}`,
      when: testsWhen(plan),
      next: times[0] ?? '',
      on: plan.short.enabled || plan.long.enabled,
      href: `/storage?open=${encodeURIComponent(disk.serial)}`,
    });
  }
  if (rows.length > 0) return rows;
  return [{ id: 'disk-tests', group: 'Always on', name: 'Disk self-tests and SMART reads', when: 'Set for each disk', next: '', on: true, href: '/storage' }];
}
