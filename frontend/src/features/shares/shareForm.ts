/**
 * @file shareForm.ts
 * @description The share editor's form as plain data: from a share to the form and back to what the server takes, the connection paths people type, and the problems worth showing before Save. The server checks the same rules again (docs/api/shares.md).
 * Used by: ShareEditor and SharesPage.
 */
import type { Share, ShareInput, ShareLevel } from '@/api';

export type AccessChoice = 'none' | ShareLevel;

export interface ShareForm {
  name: string;
  folder: string;
  guests: boolean;
  recycle: boolean;
  recycleDays: string;
  browseable: boolean;
  timeMachine: boolean;
  tmQuotaGB: string;
  /** The choice per person, by the person's id. People missing here have no access. */
  access: Record<string, AccessChoice>;
}

/** What a recycle bin keeps files for when it is switched on without a number. */
export const DEFAULT_RECYCLE_DAYS = 30;

export function emptyForm(): ShareForm {
  return { name: '', folder: '', guests: false, recycle: false, recycleDays: String(DEFAULT_RECYCLE_DAYS), browseable: true, timeMachine: false, tmQuotaGB: '', access: {} };
}

export function toForm(share: Share): ShareForm {
  const access: Record<string, AccessChoice> = {};
  for (const a of share.access) access[a.user] = a.level;
  return {
    name: share.name,
    folder: share.folder,
    guests: share.guests,
    recycle: share.recycleDays > 0,
    recycleDays: String(share.recycleDays > 0 ? share.recycleDays : DEFAULT_RECYCLE_DAYS),
    browseable: share.browseable,
    timeMachine: share.timeMachine,
    tmQuotaGB: share.tmQuotaGB > 0 ? String(share.tmQuotaGB) : '',
    access,
  };
}

function wholeNumber(text: string): number | null {
  const trimmed = text.trim();
  return /^\d{1,7}$/.test(trimmed) ? Number(trimmed) : null;
}

/** What the server takes. Settings that do not apply (a limit without Time Machine, days without a bin) are not sent. */
export function toInput(form: ShareForm): ShareInput {
  const access: ShareInput['access'] = [];
  for (const [user, level] of Object.entries(form.access)) {
    if (level !== 'none') access.push({ user, level });
  }
  return {
    name: form.name.trim(),
    folder: form.folder,
    guests: form.timeMachine ? false : form.guests,
    recycleDays: form.recycle && !form.timeMachine ? (wholeNumber(form.recycleDays) ?? 0) : 0,
    browseable: form.browseable,
    timeMachine: form.timeMachine,
    tmQuotaGB: form.timeMachine ? (wholeNumber(form.tmQuotaGB) ?? 0) : 0,
    access,
  };
}

const NAME = /^[A-Za-z0-9][A-Za-z0-9 ._-]{0,79}$/;

/** Why Save is not possible yet, or an empty string. */
export function formProblem(form: ShareForm): string {
  const name = form.name.trim();
  if (!name) return 'Give the share a name.';
  if (!NAME.test(name) || name.endsWith('.')) return 'A share name has letters, digits, spaces, dots, dashes and underscores, and does not end in a dot.';
  if (!form.folder) return 'Pick the folder this share opens.';
  if (form.recycle && !form.timeMachine && (wholeNumber(form.recycleDays) ?? 0) < 1) return 'The recycle bin keeps files for at least one day.';
  if (form.timeMachine && form.tmQuotaGB.trim() && wholeNumber(form.tmQuotaGB) === null) return 'The Time Machine limit is a whole number of GB.';
  return '';
}

/** The words for a share's flags in the list. */
export const FLAG_LABEL = { guests: 'Guests', recycle: 'Recycle bin', timeMachine: 'Time Machine', hidden: 'Hidden' } as const;

/** Who has access, as the list says it: "Jelle, Sam" with the writers marked by the count. */
export function accessSummary(share: Share): string {
  if (share.guests && share.access.length === 0) return 'Guests (read only)';
  if (share.access.length === 0) return 'Nobody yet';
  const writers = share.access.filter((a) => a.level === 'write').length;
  const names = share.access.map((a) => a.linuxName);
  const shown = names.length > 3 ? `${names.slice(0, 3).join(', ')} and ${names.length - 3} more` : names.join(', ');
  return writers === share.access.length ? shown : `${shown} (${writers} can change files)`;
}
