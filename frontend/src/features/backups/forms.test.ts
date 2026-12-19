/**
 * @file forms.test.ts
 * @description The job editor's and destination dialog's drafts: what they refuse in plain words, the bodies they build, and that an edit leaves empty secrets out so the stored ones stay.
 */
import { describe, expect, it } from 'vitest';
import type { BackupJob } from '@/api';
import { destinationInput, destinationProblem, emptyDestination } from './destinationForm';
import { draftOf, draftProblem, emptyDraft, inputOf } from './jobForm';

describe('job draft', () => {
  it('asks for a name, a source and a place', () => {
    const draft = emptyDraft();
    expect(draftProblem(draft, false)).toMatch(/name/);
    draft.name = 'Photos';
    expect(draftProblem(draft, false)).toMatch(/at least one app, folder/);
    draft.folders = 'photos';
    expect(draftProblem(draft, false)).toMatch(/full path/);
    draft.folders = '/mnt/photos';
    expect(draftProblem(draft, false)).toMatch(/place to keep/);
    draft.destinations = ['d1'];
    expect(draftProblem(draft, false)).toBeNull();
    draft.retention = { daily: 0, weekly: 0, monthly: 0 };
    expect(draftProblem(draft, false)).toMatch(/at least one restore point/);
  });

  it('builds the request body', () => {
    const draft = emptyDraft(['d1']);
    Object.assign(draft, { name: ' Family ', apps: { immich: 'dump' }, folders: '/mnt/a\n/mnt/a\n /mnt/b ', kind: 'weekly', weekday: 3, time: '04:30' });
    expect(inputOf(draft)).toEqual({
      name: 'Family',
      enabled: true,
      sources: { apps: [{ slug: 'immich', consistency: 'dump' }], folders: ['/mnt/a', '/mnt/b'], settings: false },
      destinations: ['d1'],
      schedule: { kind: 'weekly', time: '04:30', weekday: 3 },
      retention: { daily: 7, weekly: 4, monthly: 12 },
      dumpMode: 'auto',
    });
  });

  it('round-trips a job and lets the settings job have no sources chosen', () => {
    const job = {
      name: 'Settings', enabled: true, system: true, destinations: ['d1'], dumpMode: 'auto',
      sources: { apps: [], folders: [], settings: true },
      schedule: { kind: 'custom', cron: '0 3 * * *' },
      retention: { daily: 7, weekly: 4, monthly: 12 },
    } as unknown as BackupJob;
    const draft = draftOf(job);
    expect(inputOf(draft).schedule).toEqual({ kind: 'custom', cron: '0 3 * * *' });
    expect(draftProblem({ ...draft, settings: false }, true)).toBeNull();
    expect(draftProblem({ ...draft, cron: '0 3 *' }, true)).toMatch(/five fields/);
  });
});

describe('destination draft', () => {
  it('checks each kind', () => {
    const local = { ...emptyDestination('local'), name: 'Disk', path: '/srv/yard/backups' };
    expect(destinationProblem(local, false)).toMatch(/outside \/srv\/yard/);
    expect(destinationProblem({ ...emptyDestination('usb'), name: 'USB' }, false)).toMatch(/Choose the backup disk/);
    const s3 = { ...emptyDestination('s3'), name: 'Cloud', endpoint: 'http://x', bucket: 'b' };
    expect(destinationProblem(s3, false)).toMatch(/https/);
    expect(destinationProblem({ ...s3, endpoint: 'https://x' }, false)).toMatch(/access key/);
    expect(destinationProblem({ ...s3, endpoint: 'https://x' }, true)).toBeNull();
    const sftp = { ...emptyDestination('sftp'), name: 'NAS', host: 'nas', user: 'me', remotePath: '/b' };
    expect(destinationProblem(sftp, false)).toMatch(/private key/);
  });

  it('sends the kind only when creating and credentials as typed', () => {
    const s3 = { ...emptyDestination('s3'), name: 'Cloud', endpoint: 'https://e', bucket: 'b', region: 'r', prefix: 'yard', accessKey: 'AK', secretKey: 'SK' };
    expect(destinationInput(s3, false)).toEqual({ name: 'Cloud', kind: 's3', config: { endpoint: 'https://e', bucket: 'b', region: 'r', prefix: 'yard' }, credentials: { accessKey: 'AK', secretKey: 'SK' } });
    const edit = destinationInput({ ...s3, accessKey: '', secretKey: '' }, true);
    expect(edit).not.toHaveProperty('kind');
    expect(edit.credentials).toEqual({ accessKey: '', secretKey: '' });
  });
});
