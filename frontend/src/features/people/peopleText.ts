/**
 * @file peopleText.ts
 * @description The words and small rules of the People screens: role names, a person's hue and initial, the last-seen line, what Samba's state means, and the checks a form makes before it asks the server (which checks everything again).
 * Used by: the People screens.
 */
import type { LoginChoice, Person, Role, SambaState } from '@/api';
import { formatWhen, parseTime } from '@/lib/format';

export const ROLE_LABEL: Record<Role, string> = { admin: 'Admin', member: 'Member' };

export const LOGIN_LABEL: Record<LoginChoice, string> = { none: 'None', shell: 'Shell', sudo: 'Shell and sudo' };

export const LOGIN_CHOICES: { value: LoginChoice; label: string }[] = [
  { value: 'none', label: LOGIN_LABEL.none },
  { value: 'shell', label: LOGIN_LABEL.shell },
  { value: 'sudo', label: LOGIN_LABEL.sudo },
];

export function initialOf(person: Pick<Person, 'name' | 'linuxName'>): string {
  return (person.name || person.linuxName).slice(0, 1).toUpperCase();
}

/** "Now" within five minutes, else the activity card's short date; a person who never signed in has none. */
export function lastSeenText(person: Person, now: Date = new Date()): string {
  if (!person.lastSeen) return '—';
  if (now.getTime() - parseTime(person.lastSeen).getTime() < 5 * 60 * 1000) return 'Now';
  return formatWhen(person.lastSeen, now);
}

export function sambaText(state: SambaState): string {
  switch (state) {
    case 'ok':
      return 'Set';
    case 'pending':
      return 'Set at their next sign-in'
    case 'none':
      return 'No shares yet'
    case 'missing':
      return 'Missing';
    case 'changed':
      return 'Changed outside Yard';
    case 'off':
      return 'File sharing is not set up yet';
  }
}

/** The Linux name rule (docs/api/people.md); empty when fine. */
export function nameProblem(name: string): string {
  if (!/^[a-z_][a-z0-9_-]{0,28}$/.test(name)) return 'Use lowercase letters, digits, - and _, starting with a letter, at most 29 characters.';
  if (name.startsWith('yp-')) return 'Names starting with yp- are kept for the share accounts.';
  return '';
}

export function passwordProblem(password: string): string {
  if (password.length < 10) return 'Use at least 10 characters.';
  if (password.length > 72) return 'Use at most 72 characters.';
  if (/[\r\n]/.test(password)) return 'The password can’t contain line breaks.';
  return '';
}

/** One key per line, blank lines dropped. */
export function keysFromText(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
}

/** "2 keys · sudo" for an admin with SSH, "Off" without; only admins with a Linux login have SSH. */
export function sshText(person: Pick<Person, 'ssh' | 'sshKeys' | 'sudo'>): string {
  if (!person.ssh) return 'Off';
  const keys = `${person.sshKeys.length} ${person.sshKeys.length === 1 ? 'key' : 'keys'}`;
  return person.sudo ? `${keys} · sudo` : keys;
}

/** "New files today" when the home folder changed today, else when it last changed; empty when not known. */
export function homeChangedText(person: Pick<Person, 'homeChangedAt'>, now: Date = new Date()): string {
  if (!person.homeChangedAt) return '';
  const date = parseTime(person.homeChangedAt);
  if (Number.isNaN(date.getTime())) return '';
  return date.toDateString() === now.toDateString() ? 'New files today' : `Changed ${formatWhen(person.homeChangedAt, now)}`;
}

/** What each flag is about (the label of its row) and its state in a word. */
const FLAG_ROWS: Record<string, [label: string, word: string]> = {
  missing: ['Account', 'Gone'],
  uid: ['Account number', 'Changed outside Yard'],
  shell: ['Server sign-in', 'Changed outside Yard'],
  password: ['Password', 'Changed outside Yard'],
  samba: ['Share password', 'Changed outside Yard'],
  'samba-missing': ['Share password', 'Missing'],
  sudo: ['Admin rights', 'Changed outside Yard'],
  partial: ['Password', 'Only partly changed'],
  restored: ['Password', 'Restored from a backup'],
};

/** The sentences for a person's flags, once each: a changed password flags both the server and the shares, which read the same to a person. */
export function flagMessages(flags: readonly { code: string; message: string }[]): string[] {
  const hasPassword = flags.some((f) => f.code === 'password');
  return [...new Set(flags.filter((f) => !(hasPassword && f.code === 'samba')).map((f) => f.message))];
}

export function flagRow(code: string): { label: string; word: string } {
  const [label, word] = FLAG_ROWS[code] ?? ['Account', 'Changed outside Yard'];
  return { label, word };
}

/** What fixes a person's flags: the password again, removing a gone account, or accepting the change. */
export function flagFix(flags: readonly { code: string }[]): 'password' | 'remove' | 'accept' | null {
  if (flags.length === 0) return null;
  if (flags.some((f) => f.code === 'missing')) return 'remove';
  if (flags.some((f) => ['password', 'samba', 'samba-missing', 'partial', 'restored'].includes(f.code))) return 'password';
  return 'accept';
}

export function keyLabel(key: string): string {
  const parts = key.split(/\s+/);
  return parts[2] ? `${parts[0]} ${parts[2]}` : (parts[0] ?? key);
}

/** A valid-looking e-mail address (the server checks again). */
export function emailProblem(email: string): string {
  return /^[^\s@<>,;"]+@[^\s@<>,;"]+\.[^\s@<>,;"]+$/.test(email.trim()) ? '' : 'Enter an e-mail address like anna@example.com.';
}
