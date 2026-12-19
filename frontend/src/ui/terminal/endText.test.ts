/**
 * @file endText.test.ts
 * @description How a finished shell session is worded: a clean exit, an exit code, "no shell in this container" for 126 and 127, the idle timeout, an error, and a plain close.
 */
import { describe, expect, it } from 'vitest';
import { endText } from './endText';

describe('endText', () => {
  it('words each way a session ends', () => {
    expect(endText({ kind: 'exit', code: 0 })).toBe('The shell ended.');
    expect(endText({ kind: 'exit', code: 2 })).toBe('The shell ended with exit code 2.');
    expect(endText({ kind: 'exit', code: 127 })).toMatch(/no shell/);
    expect(endText({ kind: 'exit', code: 126 })).toMatch(/no shell/);
    expect(endText({ kind: 'timeout', message: '' })).toMatch(/idle/);
    expect(endText({ kind: 'error', message: 'Docker did not answer.' })).toBe('Docker did not answer.');
    expect(endText({ kind: 'closed' })).toBe('The connection was closed.');
  });
});
