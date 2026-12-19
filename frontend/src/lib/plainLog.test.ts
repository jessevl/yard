/**
 * @file plainLog.test.ts
 * @description The raw job log without the runner's "Started <kind>." line and the time stamps.
 */
import { describe, expect, it } from 'vitest';
import { plainLog } from './useJob';

describe('plainLog', () => {
  it('drops the Started line and the stamps', () => {
    expect(plainLog(['2026-12-01T10:00:00Z Started host.updates.install.', '2026-12-01T10:00:01Z $ apt-get update', '2026-12-01T10:00:02Z Finished.'])).toEqual(['$ apt-get update', 'Finished.']);
  });
});
