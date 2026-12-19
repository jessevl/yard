/**
 * @file shareForm.test.ts
 * @description The share form: what is sent to the server, which settings drop out when they do not apply, and the problems shown before Save.
 */
import { describe, expect, it } from 'vitest';
import type { Share } from '@/api';
import { accessSummary, emptyForm, formProblem, toForm, toInput } from './shareForm';

const SHARE: Share = {
  id: 's1', name: 'Media', folder: 'f1', folderName: 'Media', folderPath: '/mnt/data/Media', guests: false, recycleDays: 30, browseable: true, timeMachine: false, tmQuotaGB: 0,
  access: [{ user: 'u1', linuxName: 'jelle', level: 'write' }, { user: 'u2', linuxName: 'sam', level: 'read' }],
  paths: { windows: '\\\\orchard\\Media', mac: 'smb://orchard.local/Media' }, sizeBytes: null, flags: ['recycle'], problem: '',
};

describe('shareForm', () => {
  it('round-trips a share', () => {
    const input = toInput(toForm(SHARE));
    expect(input).toEqual({ name: 'Media', folder: 'f1', guests: false, recycleDays: 30, browseable: true, timeMachine: false, tmQuotaGB: 0, access: [{ user: 'u1', level: 'write' }, { user: 'u2', level: 'read' }] });
  });

  it('leaves out people with no access and settings that do not apply', () => {
    const form = { ...emptyForm(), name: ' Backups ', folder: 'f2', guests: true, recycle: true, timeMachine: true, tmQuotaGB: '500', access: { u1: 'none' as const, u2: 'write' as const } };
    expect(toInput(form)).toMatchObject({ name: 'Backups', guests: false, recycleDays: 0, timeMachine: true, tmQuotaGB: 500, access: [{ user: 'u2', level: 'write' }] });
    expect(toInput({ ...emptyForm(), name: 'X', folder: 'f', tmQuotaGB: '900' }).tmQuotaGB).toBe(0);
  });

  it('says what is missing', () => {
    expect(formProblem(emptyForm())).toMatch(/name/);
    expect(formProblem({ ...emptyForm(), name: 'a]b', folder: 'f' })).toMatch(/letters/);
    expect(formProblem({ ...emptyForm(), name: 'Media' })).toMatch(/folder/);
    expect(formProblem({ ...emptyForm(), name: 'Media', folder: 'f', recycle: true, recycleDays: '0' })).toMatch(/recycle/i);
    expect(formProblem({ ...emptyForm(), name: 'Media', folder: 'f', timeMachine: true, tmQuotaGB: 'lots' })).toMatch(/GB/);
    expect(formProblem({ ...emptyForm(), name: 'Media', folder: 'f' })).toBe('');
  });

  it('summarises who has access', () => {
    expect(accessSummary(SHARE)).toBe('jelle, sam (1 can change files)');
    expect(accessSummary({ ...SHARE, access: [] })).toBe('Nobody yet');
    expect(accessSummary({ ...SHARE, access: [], guests: true })).toBe('Guests (read only)');
  });
});
