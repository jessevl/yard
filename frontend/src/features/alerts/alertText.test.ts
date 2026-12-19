/**
 * @file alertText.test.ts
 * @description The rule words and the range checks the rule panel runs before it saves.
 */
import { describe, expect, it } from 'vitest';
import { ruleHelp, ruleName, ruleSummary, validateRule } from './alertText';

describe('alertText', () => {
  it('names known rules and shows unknown keys as they are', () => {
    expect(ruleName('disk_usage')).toBe('A disk is filling up');
    expect(ruleName('new_rule')).toBe('new_rule');
  });
  it('words the waiting-for-a-disk rule and gives it one help line', () => {
    expect(ruleName('app_waiting')).toBe('An app waits for a disk');
    expect(ruleHelp('app_waiting')).toBe('Alerts when an app cannot start because its disk is not ready.');
    expect(ruleHelp('disk_usage')).toBe('');
  });
  it('summarises numbers and the duration', () => {
    expect(ruleSummary({ watchPercent: 80, failedPercent: 90 }, 0)).toBe('Watch at 80% · Failed at 90%');
    expect(ruleSummary({}, 120)).toBe('for 2 min');
  });
  it('checks ranges and watch below failed', () => {
    expect(validateRule({ watchPercent: 80, failedPercent: 90 }, 0)).toBeNull();
    expect(validateRule({ watchPercent: 95, failedPercent: 90 }, 0)).toMatch(/below/);
    expect(validateRule({ watchPercent: 0, failedPercent: 90 }, 0)).toMatch(/1 to 100/);
    expect(validateRule({}, 2000)).toMatch(/0 to 1440/);
    expect(validateRule({ availablePercent: 0 }, 5)).toBeNull();
  });
});

describe('durationWords', () => {
  it('says a day as a day, not minutes', async () => {
    const { durationWords } = await import('./alertText');
    expect(durationWords(86400)).toBe('1 day');
    expect(durationWords(21600)).toBe('6 hours');
    expect(durationWords(300)).toBe('5 min');
    expect(durationWords(90)).toBe('90 s');
    expect(ruleSummary({}, 86400)).toBe('for 1 day');
  });
});
