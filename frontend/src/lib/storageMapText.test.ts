/**
 * @file storageMapText.test.ts
 * @description The three words a missing size can say (Measuring, Not measured yet, Could not measure) and how an app's places choose between them.
 */
import { describe, expect, it } from 'vitest';
import { appPartRole, appSizeState, sizeText } from './storageMapText';

describe('sizeText', () => {
  it('prints the size when there is one', () => {
    expect(sizeText(210e6, 'measured').text).toBe('210 MB');
  });
  it('says Measuring only while a run includes the path', () => {
    expect(sizeText(null, 'measuring')).toEqual({ text: 'Measuring' });
  });
  it('says Not measured yet when it waits, or when nothing is known', () => {
    expect(sizeText(null, 'pending').text).toBe('Not measured yet');
    expect(sizeText(null).text).toBe('Not measured yet');
  });
  it('says Could not measure with the error as the hover text', () => {
    expect(sizeText(null, 'failed', 'permission denied')).toEqual({ text: 'Could not measure', title: 'Yard could not measure this: permission denied' });
  });
});

describe('appSizeState', () => {
  const place = (state: 'measuring' | 'pending' | 'failed' | 'measured', bytes: number | null, error?: string) => ({ path: '/p', bytes, state, error });
  it('lets measuring win over pending over failed', () => {
    expect(appSizeState([place('failed', null, 'x'), place('pending', null)]).state).toBe('pending');
    expect(appSizeState([place('pending', null), place('measuring', null)]).state).toBe('measuring');
    expect(appSizeState([place('measured', 1), place('failed', null, 'denied')])).toEqual({ state: 'failed', error: 'denied' });
  });
  it('is pending for an old answer that has no places', () => {
    expect(appSizeState(undefined).state).toBe('pending');
  });
});

describe('appPartRole', () => {
  it('uses the role the backend sends', () => {
    expect(appPartRole({ role: 'files' }, { use: ['apps'] })).toBe('files');
    expect(appPartRole({ role: 'data' }, { use: ['files'] })).toBe('data');
  });
  it('falls back to the disk: files-only is files, anything else data', () => {
    expect(appPartRole({}, { use: ['files'] })).toBe('files');
    expect(appPartRole({}, { use: ['apps', 'files'] })).toBe('data');
    expect(appPartRole({}, { use: [] })).toBe('data');
  });
});
