/**
 * @file sheetModel.ts
 * @description The pure parts of the three-question sheet: the apex of a typed domain, whether it looks like a domain, the sub-name's rule, the full name that is saved, where each guided provider's token page is, and the app addresses shown before "Turn on" (Yard's own name and each route's, under the sub-name).
 * Used by: HomeSheet, SheetDomain, SheetAccess, SheetName.
 */
import type { Route } from '@/api';

const LABEL = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/;

/** A name with at least two labels, each made of letters, digits and hyphens. */
export function looksLikeDomain(value: string): boolean {
  const parts = value.trim().toLowerCase().split('.');
  return parts.length >= 2 && parts.every((p) => LABEL.test(p)) && (parts[parts.length - 1] ?? '').length >= 2;
}

export function validSub(value: string): boolean {
  const parts = value.trim().toLowerCase().split('.');
  return parts.every((p) => LABEL.test(p));
}

/** What a saved name splits into for the sheet: `home.verbeek.example` is the sub `home` on `verbeek.example`. A two-label name has no sub. */
export function splitSaved(domain: string): { sub: string; apex: string } {
  const parts = domain.split('.');
  return parts.length >= 3 ? { sub: parts[0] ?? 'home', apex: parts.slice(1).join('.') } : { sub: 'home', apex: domain };
}

export function fullName(sub: string, apex: string): string {
  return `${sub.trim().toLowerCase()}.${apex.trim().toLowerCase()}`;
}

/** Where to make the token, for the guided providers (the page to open, not a deep link that may move). */
export const TOKEN_PAGE: Record<string, string> = {
  infomaniak: 'https://manager.infomaniak.com/',
  cloudflare: 'https://dash.cloudflare.com/profile/api-tokens',
  desec: 'https://desec.io/tokens',
  hetzner: 'https://dns.hetzner.com/',
  ovh: 'https://api.ovh.com/createToken/',
  transip: 'https://www.transip.nl/cp/account/api/',
};

export interface PreviewApp {
  prefix: string;
  host: string;
  local: string;
}

/** The addresses the apps would get: Yard's own name and each route's `.local` name, with the prefix moved under the domain. */
export function previewApps(yardHost: string, routes: readonly Pick<Route, 'host'>[], full: string): PreviewApp[] {
  const seen = new Set<string>();
  const out: PreviewApp[] = [];
  for (const host of [yardHost, ...routes.map((r) => r.host)]) {
    if (!host.endsWith('.local')) continue;
    const prefix = host.slice(0, -'.local'.length);
    if (!prefix || seen.has(prefix)) continue;
    seen.add(prefix);
    out.push({ prefix, host: `${prefix}.${full}`, local: host });
  }
  return out;
}
