/**
 * @file backupText.retention.test.ts
 * @description Retention in words: zero counts are left out and "keeps everything" says what no limit means.
 */
import { describe, expect, it } from 'vitest';
import { retentionText } from './backupText';

describe('retentionText', () => {
  it('leaves out zero counts', () => {
    expect(retentionText({ retention: { daily: 0, weekly: 8, monthly: 6 } })).toBe('keeps 8 weekly, 6 monthly');
  });
  it('says everything when nothing is limited', () => {
    expect(retentionText({ retention: { daily: 0, weekly: 0, monthly: 0 } })).toBe('keeps everything');
  });
});
