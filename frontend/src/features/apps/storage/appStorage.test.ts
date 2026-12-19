/**
 * @file appStorage.test.ts
 * @description What an app keeps, joined from the map: App data and Files with their disk, size and backup (the weakest piece wins), named Docker stores counted as app data on the system disk, a Files part from the label when the map lacks it, the folders inside the app by kind, the targets of each move, and the words for a backup and for a Move that is off.
 */
import { describe, expect, it } from 'vitest';
import type { Disk } from '@/api';
import { backupWord, noMoveReason, storageOf } from './appStorage';
import { backupDisk, dataDisk, disksList, labelledApp, mapOf, plainApp, spareDisk, systemDisk } from './storageFixtures';

const disks = disksList.disks as unknown as Disk[];

describe('storageOf', () => {
  it('splits an app into App data on its disk and Files on another', () => {
    const s = storageOf({ app: plainApp, map: mapOf(systemDisk, dataDisk), disks, volumes: {}, jobs: null });
    expect(s.data).toMatchObject({ role: 'data', bytes: 210e6, backup: 'covered', folders: ['/config'] });
    expect(s.data?.disk?.name).toBe('system');
    expect(s.files).toMatchObject({ role: 'files', bytes: 38e9, backup: 'uncovered' });
    expect(s.files?.disk?.name).toBe('data1');
  });

  it('counts the named stores into app data, on the system disk when the map has no part', () => {
    const s = storageOf({ app: labelledApp, map: mapOf(systemDisk), disks, volumes: { harbour_db: 90e6 }, jobs: null });
    expect(s.data?.bytes).toBe(300e6);
    expect(s.data?.backup).toBe('uncovered');
    const bare = storageOf({ app: labelledApp, map: mapOf({ ...systemDisk, parts: [] }), disks, volumes: { harbour_db: 90e6 }, jobs: null });
    expect(bare.data).toMatchObject({ bytes: 90e6, backup: 'uncovered' });
    expect(bare.data?.disk?.name).toBe('system');
  });

  it('says what each folder inside the app holds', () => {
    const s = storageOf({ app: labelledApp, map: mapOf(systemDisk, dataDisk), disks, volumes: {}, jobs: null });
    expect(s.folders.map((f) => [f.destination, f.kind])).toEqual([['/config', 'appData'], ['/books', 'files'], ['/var/lib/db', 'appData']]);
  });

  it('has a Files part from the label when the map does not list it, and offers moves only where there is a disk', () => {
    const s = storageOf({ app: labelledApp, map: mapOf({ ...systemDisk, use: ['apps', 'files'] }, { ...dataDisk, parts: [] }, spareDisk, backupDisk), disks, volumes: {}, jobs: null });
    expect(s.files).toMatchObject({ bytes: null, folders: ['/books'] });
    expect(s.files?.disk?.name).toBe('data1');
    expect(s.filesTargets.map((d) => d.name)).toEqual(['system', 'data2']);
    expect(s.dataTargets).toEqual([]);
  });

  it('has a Files part for an unsplit app from the catalogue or the label, movable off the app data’s disk', () => {
    const placement = { state: { serial: 'SYS', name: 'system' }, files: null, filesInState: true };
    const m = mapOf({ ...systemDisk, use: ['apps', 'files'] }, { ...dataDisk, parts: [] });
    const s = storageOf({ app: plainApp, map: m, disks, volumes: {}, jobs: null, placement });
    expect(s.files).toMatchObject({ role: 'files', bytes: null, state: 'pending' });
    expect(s.files?.disk?.name).toBe('system');
    expect(s.filesMovable).toBe(true);
    expect(s.filesTargets.map((d) => d.name)).toEqual(['data1']);
    // Without the catalogue: the label alone gives the part, but Yard cannot split it out.
    const labelled = { slug: 'harbour', name: 'Harbour', containers: [{ files: ['/config/books'], mounts: plainApp.containers[0]?.mounts }] } as unknown as typeof plainApp;
    const l = storageOf({ app: labelled, map: m, disks, volumes: {}, jobs: null });
    expect(l.files).toMatchObject({ role: 'files', bytes: null });
    expect(l.filesMovable).toBe(false);
  });

  it('has no Files part for an app with nothing but app data', () => {
    expect(storageOf({ app: plainApp, map: mapOf(systemDisk), disks, volumes: {}, jobs: null }).files).toBeNull();
  });
});

describe('words', () => {
  it('says each backup state with a tone', () => {
    expect(backupWord('covered')).toEqual({ tone: 'ok', text: 'Backed up' });
    expect(backupWord('uncovered')).toEqual({ tone: 'warn', text: 'Not backed up' });
    expect(backupWord('failing')?.tone).toBe('bad');
    expect(backupWord('skipped')?.tone).toBe('quiet');
    expect(backupWord('none')).toBeNull();
  });

  it('says why a Move is off', () => {
    const part = storageOf({ app: plainApp, map: mapOf(systemDisk), disks, volumes: {}, jobs: null }).data;
    expect(noMoveReason('data', part, [], false)).toBe('No other disk is set up for apps.');
    expect(noMoveReason('files', part, [], false)).toBe('Yard cannot tell this app’s files from its other data.');
    expect(noMoveReason('files', part, [], true)).toBe('No other disk is set up for files.');
    expect(noMoveReason('files', null, [], true)).toBe('This app keeps no files.');
    expect(noMoveReason('data', part, [spareDisk as never], false)).toBeNull();
  });
});

describe('an app that owns a piece of a shared folder', () => {
  const inFolder = { id: 'f9', name: 'Media stack' };
  const owned = { kind: 'app', role: 'files', ref: 'harbour', label: 'Harbour', apps: ['Harbour'], path: '/mnt/data2/media-stack/media', bytes: 5e11, inFolder, backup: { state: 'covered', jobs: [], last: null } };
  const folder = { kind: 'folder', ref: 'f9', label: 'Media stack', apps: ['Harbour', 'SABnzbd'], path: '/mnt/data2/media-stack', bytes: 6e11, backup: { state: 'covered', jobs: [], last: null } };

  it('shows Files as its piece, says which folder it is in and does not add the whole folder', () => {
    const s = storageOf({ app: plainApp, map: mapOf(systemDisk, { ...spareDisk, parts: [folder, owned] }), disks, volumes: {}, jobs: null });
    expect(s.files).toMatchObject({ role: 'files', bytes: 5e11, inFolder: 'Media stack' });
    expect(s.files?.disk?.name).toBe('data2');
  });
});
