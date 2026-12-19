/**
 * @file smtpPresets.test.ts
 * @description Mail provider presets: a known host maps to its preset, any other host is custom, none is none.
 */
import { describe, expect, it } from 'vitest';
import { presetOf, presetById } from './smtpPresets';

describe('smtp presets', () => {
  it('recognises providers by host', () => {
    expect(presetOf('smtp.gmail.com')).toBe('gmail');
    expect(presetOf('mail.example.org')).toBe('custom');
    expect(presetOf('')).toBeNull();
    expect(presetById('fastmail')).toMatchObject({ port: 465, tls: 'tls' });
  });
});
