/**
 * @file model.ts
 * @description The rules behind the parcel card as pure functions: when Yard's own update has just landed and not yet been opened, and which lines of the release notes the parcel shows. Browser storage is read and written through two guarded helpers because storage can be blocked.
 * Used by: features/overview/ParcelCard.tsx.
 */
import type { YardStatus } from '@/api';

export const PARCEL_KEY = 'yard-parcel-opened';

/** A version without the leading `v` that release tags carry. */
const bare = (version: string) => version.replace(/^v/i, '');

/** True once Yard has updated itself to the version it now runs and nobody has opened the parcel for that version. */
export function parcelDue(status: YardStatus | null, opened: string | null): boolean {
  const outcome = status?.lastOutcome;
  if (!status || !outcome || outcome.status !== 'succeeded') return false;
  if (bare(outcome.toVersion) !== bare(status.version)) return false;
  return opened !== status.version;
}

/** The first `max` bullet lines of the running release's notes; none when the latest release is not the running one. */
export function parcelLines(status: YardStatus, max = 3): string[] {
  const latest = status.check.latest;
  if (!latest || bare(latest.version) !== bare(status.version)) return [];
  return latest.notes
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => /^[-*]\s+/.test(line))
    .map((line) => line.replace(/^[-*]\s+/, '').replace(/[*_`]/g, '').trim())
    .filter(Boolean)
    .slice(0, max);
}

export function readStored(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function writeStored(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // Storage can be blocked; the card then simply comes back on the next visit.
  }
}
