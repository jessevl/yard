/**
 * @file flagMessages.test.ts
 * @description A changed password flags the server and the shares with sentences that read alike: People prints it once.
 */
import { describe, expect, it } from 'vitest';
import { flagMessages } from './peopleText';

describe('flagMessages', () => {
  it('drops the share-password sentence when the password sentence is there and repeats nothing', () => {
    const flags = [
      { code: 'password', message: 'The password was changed outside Yard.' },
      { code: 'samba', message: 'The password for the shares was changed outside Yard.' },
      { code: 'shell', message: 'The password was changed outside Yard.' },
    ];
    expect(flagMessages(flags)).toEqual(['The password was changed outside Yard.']);
  });
  it('keeps the share-password sentence on its own', () => {
    expect(flagMessages([{ code: 'samba', message: 'Shares only.' }])).toEqual(['Shares only.']);
  });
});
