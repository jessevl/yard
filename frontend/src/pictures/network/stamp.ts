/**
 * @file stamp.ts
 * @description Knowing that a certificate was renewed. This browser keeps, per public domain, the `notBefore` it last saw (`localStorage yard-cert-seen`, a JSON map). A certificate whose `notBefore` is newer than that one was renewed since the person last looked, so the gate's light flashes once; a domain this browser has never seen is not a renewal and is only recorded. Pure but for the storage helpers, which swallow a blocked storage.
 * Used by: pictures/network/WayCanvas.
 */
import type { RouteCertificate } from '@/api';
import { parseTime } from '@/lib/format';
import { readStored, writeStored } from '@/pictures/moments/model';

export const CERT_SEEN_KEY = 'yard-cert-seen';
/** How long the light's flash lasts. */
export const STAMP_MS = 600;

export type SeenCerts = Record<string, string>;

const stamped = (c: RouteCertificate) => !!c.notBefore && !Number.isNaN(parseTime(c.notBefore).getTime());

export function readSeen(): SeenCerts {
  try {
    const parsed: unknown = JSON.parse(readStored(CERT_SEEN_KEY) ?? '{}');
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
    return Object.fromEntries(Object.entries(parsed).filter((e): e is [string, string] => typeof e[1] === 'string'));
  } catch {
    return {};
  }
}

/** Whether any certificate is newer than the one this browser last saw for its domain. */
export function renewedSince(certs: readonly RouteCertificate[] | null, seen: SeenCerts): boolean {
  return (certs ?? []).some((c) => {
    const before = seen[c.domain];
    return stamped(c) && before !== undefined && parseTime(c.notBefore).getTime() > parseTime(before).getTime();
  });
}

/** Remembers every certificate's `notBefore`, so the next visit compares against these. */
export function recordSeen(certs: readonly RouteCertificate[] | null): void {
  const next = readSeen();
  for (const c of certs ?? []) if (stamped(c)) next[c.domain] = c.notBefore;
  writeStored(CERT_SEEN_KEY, JSON.stringify(next));
}
