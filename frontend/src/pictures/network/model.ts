/**
 * @file model.ts
 * @description What the three ways in look like, from what the network and Tailscale APIs report: the way in at home (the proxy runs), over the tailnet (Tailscale is connected) and public (a route is open), and the light on the public gate for its certificates. Pure, so features can import it without pulling the clay kit.
 * Used by: pictures/network/*, RoutesTab, AwayPage, ReachCard.
 */
import type { NetworkStatus, Route, RouteCertificate, TailscaleStatus } from '@/api';
import { parseTime } from '@/lib/format';
import { colourKeyOf, type ColourKey } from '@/pictures/kit/palette';

export type WayName = 'home' | 'tailnet' | 'public';
export type WayState = 'on' | 'off';
export type CertLight = 'ok' | 'warn' | 'bad';

export interface WaysModel {
  home: WayState;
  tailnet: WayState;
  public: WayState;
  /** The public gate's light; null when no route is public or the certificates have not been read yet. */
  cert: CertLight | null;
}

const DAY = 86_400_000;
const RENEW_DAYS = 14;

/** One certificate's light: more than 14 days left is ok, 14 days or fewer warn, expired, unreadable or missing bad. */
export function certLight(cert: RouteCertificate | undefined, now: number): CertLight {
  if (!cert || !cert.notAfter) return 'bad';
  const end = parseTime(cert.notAfter).getTime();
  if (Number.isNaN(end)) return 'bad';
  const left = end - now;
  if (left <= 0) return 'bad';
  return left > RENEW_DAYS * DAY ? 'ok' : 'warn';
}

/** The ways in as on or off, and the gate's light: the worst light among every public route's certificate. */
export function waysModel(i: { status: Pick<NetworkStatus, 'proxyRunning'> | null; tailscale: Pick<TailscaleStatus, 'state'> | null; routes: readonly Route[]; certificates: readonly RouteCertificate[] | null; now: number }): WaysModel {
  const open = i.routes.filter((route) => route.public);
  let cert: CertLight | null = null;
  if (open.length > 0 && i.certificates) {
    const lights = open.map((route) => certLight(i.certificates?.find((c) => c.domain === route.host), i.now));
    cert = lights.includes('bad') ? 'bad' : lights.includes('warn') ? 'warn' : 'ok';
  }
  return {
    home: i.status?.proxyRunning ? 'on' : 'off',
    tailnet: i.tailscale?.state === 'Running' ? 'on' : 'off',
    public: open.length > 0 ? 'on' : 'off',
    cert,
  };
}

/** The certificate that runs out first among those that have a date, or null. */
export function soonestExpiry(certificates: readonly RouteCertificate[] | null): RouteCertificate | null {
  let soonest: RouteCertificate | null = null;
  let at = Infinity;
  for (const cert of certificates ?? []) {
    const end = cert.notAfter ? parseTime(cert.notAfter).getTime() : NaN;
    if (!Number.isNaN(end) && end < at) {
      soonest = cert;
      at = end;
    }
  }
  return soonest;
}

/** "29 Jan", with the year when it is not this year. */
export function dayText(value: string, now: Date = new Date()): string {
  const date = parseTime(value);
  if (Number.isNaN(date.getTime())) return '';
  const year = date.getFullYear() === now.getFullYear() ? {} : { year: 'numeric' as const };
  return date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', ...year });
}

/** One route on the rings: its app's colour, and whether it is on the internet. */
export interface RingRoute {
  colour: ColourKey;
  public: boolean;
}

export interface RingsModel {
  routes: readonly RingRoute[];
}

/** The rings from the routes and the apps they go to; a route whose app is not installed is grey. */
export function ringsModel(routes: readonly Pick<Route, 'app' | 'public'>[], apps: ReadonlyArray<{ slug: string; image: string; icon: { hue: string } }>): RingsModel {
  return { routes: routes.map((route) => {
    const app = apps.find((a) => a.slug === route.app);
    return { colour: app ? colourKeyOf(app) : 'gray', public: route.public };
  }) };
}
