/**
 * @file peopleText.test.ts
 * @description The People screens' small rules: names, passwords, key lines, hues, last-seen text and the browser line of a session.
 */
import { describe, expect, it } from 'vitest';
import type { Person } from '@/api';
import { browserName } from './browserName';
import { hueOf } from '@/lib/hue';
import { flagFix, homeChangedText, keyLabel, keysFromText, lastSeenText, nameProblem, passwordProblem, sshText } from './peopleText';

const person = (lastSeen: string | null): Person => ({
  id: '1', linuxName: 'sam', name: 'Sam', email: 'sam@example.com', role: 'member', owner: false, login: 'none', loginPending: false, shareUser: '', uid: 1001, sudo: false, ssh: false, sshKeys: [], totp: false, note: '', adopted: false,
  flags: [], samba: 'ok', lastSeen, homeChangedAt: null, you: false, shares: [],
});

describe('peopleText', () => {
  it('checks Linux names and passwords', () => {
    expect(nameProblem('sam')).toBe('');
    expect(nameProblem('Sam')).not.toBe('');
    expect(nameProblem('1sam')).not.toBe('');
    expect(passwordProblem('short')).not.toBe('');
    expect(passwordProblem('long enough password')).toBe('');
    expect(passwordProblem('line\nbreak is not ok')).not.toBe('');
  });

  it('splits keys one per line and labels them', () => {
    expect(keysFromText(' ssh-ed25519 AAAA a@b \n\n ssh-rsa BBBB ')).toEqual(['ssh-ed25519 AAAA a@b', 'ssh-rsa BBBB']);
    expect(keyLabel('ssh-ed25519 AAAA laptop')).toBe('ssh-ed25519 laptop');
    expect(keyLabel('ssh-rsa BBBB')).toBe('ssh-rsa');
  });

  it('gives a person the same hue every time, never red', () => {
    expect(hueOf('sam')).toBe(hueOf('sam'));
    for (const name of ['sam', 'nina', 'printer', 'jelle', 'kim', 'anna']) expect(hueOf(name)).not.toBe('red');
  });

  it('says Now for a visit in the last minutes and a dash for people who never sign in', () => {
    const now = new Date('2026-10-29T10:00:00Z');
    expect(lastSeenText(person(null), now)).toBe('—');
    expect(lastSeenText(person('2026-10-29T09:58:00Z'), now)).toBe('Now');
  });

  it('names a browser and a system from a user agent', () => {
    expect(browserName('Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:130.0) Gecko/20100101 Firefox/130.0')).toBe('Firefox on Windows');
    expect(browserName('Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Safari/604.1')).toBe('Safari on iOS');
    expect(browserName('')).toBe('Unknown browser');
  });
});

describe('card words', () => {
  it('words SSH, the home folder and what fixes a flag', () => {
    expect(sshText({ ssh: false, sshKeys: [], sudo: false })).toBe('Off');
    expect(sshText({ ssh: true, sshKeys: ['a', 'b'], sudo: true })).toBe('2 keys · sudo');
    expect(sshText({ ssh: true, sshKeys: ['a'], sudo: false })).toBe('1 key');
    const now = new Date(2026, 10, 9, 12, 0);
    expect(homeChangedText({ homeChangedAt: null }, now)).toBe('');
    expect(homeChangedText({ homeChangedAt: new Date(2026, 10, 9, 8, 0).toISOString() }, now)).toBe('New files today');
    expect(flagFix([])).toBeNull();
    expect(flagFix([{ code: 'samba' }])).toBe('password');
    expect(flagFix([{ code: 'missing' }])).toBe('remove');
    expect(flagFix([{ code: 'sudo' }])).toBe('accept');
  });
});
