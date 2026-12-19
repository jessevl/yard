/**
 * @file platform.test.ts
 * @description Which platform's trust steps open first for common browsers.
 */
import { describe, expect, it } from 'vitest';
import { guessPlatform } from './platform';

describe('guessPlatform', () => {
  it.each([
    ['Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit', 'ios'],
    ['Mozilla/5.0 (Linux; Android 14; Pixel 8) Chrome/120', 'android'],
    ['Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120', 'windows'],
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605', 'mac'],
    ['Mozilla/5.0 (X11; Linux x86_64) Firefox/120', 'linux'],
    ['', 'mac'],
  ])('%s -> %s', (agent, platform) => {
    expect(guessPlatform(agent)).toBe(platform);
  });
});
