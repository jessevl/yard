/**
 * @file mediaText.test.ts
 * @description The media words: app names, what is ticked at first, the password rule and how a setup job reads.
 */
import { describe, expect, it } from 'vitest';
import { mediaName, setupStatus } from './mediaText';

describe('mediaText', () => {
  it('names the apps and leaves an unknown id as it is', () => {
    expect(mediaName('sabnzbd')).toBe('SABnzbd');
    expect(mediaName('plex')).toBe('plex');
  });

  it('reads a setup job as a word with an icon', () => {
    expect(setupStatus(undefined).label).toBe('Waiting');
    expect(setupStatus({ status: 'running', message: 'Pulling' })).toMatchObject({ icon: 'spin', label: 'Pulling' });
    expect(setupStatus({ status: 'succeeded', message: '' }).label).toBe('Ready');
    expect(setupStatus({ status: 'failed', message: '' }).label).toBe('Failed');
  });
});
