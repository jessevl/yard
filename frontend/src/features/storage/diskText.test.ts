/**
 * @file diskText.test.ts
 * @description Tests for the Disks screen's words: the status chip per state, "years on", the schedule text and the next free name.
 */
import { describe, expect, it } from 'vitest';
import type { Disk } from '@/api';
import { diskStatus, growthText, longScheduleText, nameProblem, nextName, poweredOn, shortScheduleText } from './diskText';

const base = {
  id: 'a', serial: 's', name: 'data1', model: 'WD Red', path: '/dev/sda', kind: 'HDD', size: 8e12, role: 'data', use: [], suggestedUse: [], useHint: '', mount: '/mnt/data1', fs: 'ext4', uuid: 'u', attached: true,
  mounted: true, new: false, hasData: true, ejected: false, managed: true, usage: null, partitions: [], lastSeen: null, job: '', health: 'ok', findings: [], smartSupported: true,
  temperature: 34, powerOnHours: 100, wearUsed: -1, testRunning: false, asleep: false, tests: null,
} as Disk;

describe('diskStatus', () => {
  it('names every state in words', () => {
    expect(diskStatus(base).label).toBe('Healthy');
    expect(diskStatus({ ...base, health: 'watch' })).toMatchObject({ label: 'Watch', tone: 'warn' });
    expect(diskStatus({ ...base, health: 'failed' })).toMatchObject({ label: 'Failing', tone: 'bad' });
    expect(diskStatus({ ...base, health: 'unknown' }).label).toBe('No health data');
    expect(diskStatus({ ...base, attached: false }).label).toBe('Not attached');
    expect(diskStatus({ ...base, ejected: true, mounted: false }).label).toBe('Ejected');
    expect(diskStatus({ ...base, mounted: false }).label).toBe('Not ready');
    expect(diskStatus({ ...base, new: true }).label).toBe('New');
  });
});

describe('text', () => {
  it('describes growth', () => {
    expect(growthText(undefined)).toBe('');
    expect(growthText([[0, 1e12]])).toBe('');
    expect(growthText([[0, 1e12], [30 * 86400, 1.12e12]])).toBe('+120 GB in 30 days');
    expect(growthText([[0, 1e12], [10 * 86400, 0.9e12]])).toBe('−100 GB in 10 days');
    expect(growthText([[0, 1e12], [86400, 1e12 + 100]])).toBe('No change');
  });
  it('says how long a disk has been on', () => {
    expect(poweredOn(27250)).toBe('3.1 years on');
    expect(poweredOn(1530)).toBe('64 days on');
    expect(poweredOn(30)).toBe('30 hours on');
  });
  it('writes the schedule in words', () => {
    expect(shortScheduleText({ enabled: true, weekday: 0, hour: 3 })).toBe('Sunday at 03:00');
    expect(shortScheduleText({ enabled: false, weekday: 0, hour: 3 })).toBe('Off');
    expect(longScheduleText({ enabled: true, day: 1, hour: 2 })).toBe('The 1st at 02:00');
    expect(longScheduleText({ enabled: true, day: 22, hour: 2 })).toBe('The 22nd at 02:00');
    expect(longScheduleText({ enabled: true, day: 11, hour: 2 })).toBe('The 11th at 02:00');
  });
  it('picks the next free name and checks names', () => {
    expect(nextName([base, { ...base, name: 'data3' }])).toBe('data2');
    expect(nextName([], 'usb')).toBe('usb1');
    expect(nameProblem('data3')).toBeNull();
    expect(nameProblem('Data')).not.toBeNull();
    expect(nameProblem('1disk')).not.toBeNull();
    expect(nameProblem('waytoolonganame')).not.toBeNull();
  });
});
