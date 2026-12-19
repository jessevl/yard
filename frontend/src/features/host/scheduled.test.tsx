/**
 * @file scheduled.test.tsx
 * @description The Scheduled tasks list gathers the host, backup and standing schedules with where each is changed, and the About page shows the running version.
 */
import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { BackupJob, Disk, HostUpdateSettings, PowerSchedule } from '@/api';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { AboutPage } from './AboutPage';
import { powerWhen, scheduledRows } from './scheduledText';

const updates: HostUpdateSettings = { autoRestart: false, unattended: true, schedule: { mode: 'nightly', time: '03:30', at: '2026-11-03T03:30:00+01:00' } };
const power: PowerSchedule = { enabled: true, time: '04:00', days: [1, 5], lastRun: '' };
const disk = (patch: Partial<Disk>) => ({ id: 'd1', serial: 'S 1', name: 'data2', model: 'WD', tests: { short: { enabled: true, weekday: 0, hour: 3 }, long: { enabled: true, day: 1, hour: 2 }, nextShort: '2026-11-01T03:00:00Z', nextLong: '2026-11-01T02:00:00Z' }, ...patch }) as Disk;
const job = (patch: Partial<BackupJob>) => ({ id: 'j1', name: 'Nightly', enabled: true, schedule: { kind: 'daily', time: '02:00' }, status: { nextRun: '2026-10-31T02:00:00Z' }, ...patch }) as BackupJob;

describe('scheduled tasks', () => {
  it('words the restart days', () => {
    expect(powerWhen(power)).toBe('Monday, Friday 04:00');
    expect(powerWhen({ ...power, days: [] })).toBe('Every day 04:00');
    expect(powerWhen({ ...power, enabled: false })).toBe('Off');
  });

  it('lists host, backup and standing schedules with where each is changed', () => {
    const rows = scheduledRows({ updates, power, jobs: [job({}), job({ id: 'j2', name: 'Off job', enabled: false })] });
    const byId = Object.fromEntries(rows.map((r) => [r.id, r]));
    expect(byId['host-install']).toMatchObject({ when: 'Every night 03:30', href: '/host', on: true });
    expect(byId['host-install-once']?.next).toBe('2026-11-03T03:30:00+01:00');
    expect(byId['host-restart']).toMatchObject({ href: '/host/power', on: true });
    expect(byId['backup-j1']).toMatchObject({ when: 'Every day 02:00', next: '2026-10-31T02:00:00Z', href: '/backups' });
    expect(byId['backup-j2']).toMatchObject({ when: 'Off', next: '', on: false });
    expect(byId['disk-tests']?.href).toBe('/storage');
  });

  it('lists each disk with its own tests and links to it', () => {
    const rows = scheduledRows({ updates: null, power: null, jobs: [], disks: [disk({}), disk({ id: 'd2', serial: 'S2', name: 'backup', tests: { short: { enabled: false, weekday: 0, hour: 3 }, long: { enabled: false, day: 1, hour: 2 }, nextShort: null, nextLong: null } }), disk({ id: 'd3', tests: null })] });
    const byId = Object.fromEntries(rows.map((r) => [r.id, r]));
    expect(byId['disk-tests']).toBeUndefined();
    expect(byId['disk-tests-d3']).toBeUndefined();
    expect(byId['disk-tests-d1']).toMatchObject({ when: 'Short Sunday 03:00, long on day 1 at 02:00', next: '2026-11-01T02:00:00Z', href: '/storage?open=S%201', on: true });
    expect(byId['disk-tests-d2']).toMatchObject({ when: 'Off', next: '', on: false });
  });

  it('shows the running version on About', () => {
    useYardUpdateStore.setState({ status: { version: '0.1.1', image: 'ghcr.io/jessevl/yard:0.1.1', updateAvailable: false } as never, load: async () => undefined });
    render(<AboutPage />);
    expect(screen.getByText('0.1.1')).toBeTruthy();
    expect(screen.getByRole('link', { name: /^Recovery key/ })).toHaveAttribute('href', '/backups');
  });
});
