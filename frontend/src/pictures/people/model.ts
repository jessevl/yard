/**
 * @file model.ts
 * @description What a person's mailbox looks like: the flag is up when their home folder changed today (local time), in the colour the person has everywhere else; the admin's box has a brass knob. Pure, so the People page can use the words without pulling the clay kit.
 * Used by: pictures/people/*, PeoplePage.
 */
import type { Person } from '@/api';
import { parseTime } from '@/lib/format';
import { hueOf } from '@/lib/hue';
import { HUE_NAMES, type HueName } from '@frameer/lib/hues';

export interface MailboxModel {
  flag: boolean;
  hue: HueName;
  admin: boolean;
}

/** True when `value` (RFC 3339) falls on the same calendar day as `now`, in the browser's local time. */
export function isToday(value: string | null, now: Date): boolean {
  if (!value) return false;
  const date = parseTime(value);
  return !Number.isNaN(date.getTime()) && date.toDateString() === now.toDateString();
}

export function mailboxModel(person: Pick<Person, 'linuxName' | 'role' | 'homeChangedAt'>, now: Date = new Date()): MailboxModel {
  const hue = hueOf(person.linuxName);
  return {
    flag: isToday(person.homeChangedAt, now),
    hue: (HUE_NAMES as readonly string[]).includes(hue) ? (hue as HueName) : 'gray',
    admin: person.role === 'admin',
  };
}

/** The words under a mailbox: "Admin · new files today", "Shares". */
export function mailboxWords(person: Pick<Person, 'role'>, flag: boolean): string {
  const role = person.role === 'admin' ? 'Admin' : 'Shares';
  return flag ? `${role} · new files today` : role;
}
