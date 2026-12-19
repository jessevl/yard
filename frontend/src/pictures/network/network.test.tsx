/**
 * @file network.test.tsx
 * @description The ways in: which are open and the certificate light (boundaries at 15, 14 and 0 days and a missing certificate), the soonest end date, the rings (a puck per route in its app's colour, public ones outside, at most ten and eight), drawing in light, dark, at 375 px and with reduced motion, and the lazy picture boxes.
 * Used by: the test run.
 */
import { render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Route, RouteCertificate } from '@/api';
import { Clay } from '@frameer/clay/clay';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { drawRings, MAX_IN, MAX_OUT, pucksOf } from './drawRings';
import { drawWay } from './drawWays';
import { RingsPicture, WayPicture } from './index';
import { certLight, dayText, ringsModel, soonestExpiry, waysModel, type WaysModel } from './model';

const NOW = Date.parse('2026-11-01T12:00:00Z');
const DAY = 86_400_000;
const route = (host: string, pub: boolean) => ({ id: host, host, public: pub }) as Route;
const cert = (domain: string, daysLeft: number | null): RouteCertificate => ({
  domain,
  issuer: 'Let’s Encrypt',
  notBefore: daysLeft === null ? '' : new Date(NOW - 60 * DAY).toISOString(),
  notAfter: daysLeft === null ? '' : new Date(NOW + daysLeft * DAY).toISOString(),
});
const ways = (patch: Partial<WaysModel> = {}): WaysModel => ({ home: 'on', tailnet: 'on', public: 'on', cert: 'ok', ...patch });

describe('waysModel', () => {
  it('opens each way from what the APIs report', () => {
    const on = waysModel({ status: { proxyRunning: true }, tailscale: { state: 'Running' }, routes: [route('a.example.net', true)], certificates: [cert('a.example.net', 40)], now: NOW });
    expect(on).toEqual({ home: 'on', tailnet: 'on', public: 'on', cert: 'ok' });
    const off = waysModel({ status: { proxyRunning: false }, tailscale: { state: 'NeedsLogin' }, routes: [route('a.local', false)], certificates: [], now: NOW });
    expect(off).toEqual({ home: 'off', tailnet: 'off', public: 'off', cert: null });
    expect(waysModel({ status: null, tailscale: null, routes: [], certificates: null, now: NOW }).home).toBe('off');
  });

  it('lights the gate by the certificates: more than 14 days ok, 14 or fewer warn, expired or missing bad', () => {
    const light = (days: number | null) => waysModel({ status: null, tailscale: null, routes: [route('a.example.net', true)], certificates: [cert('a.example.net', days)], now: NOW }).cert;
    expect(light(15)).toBe('ok');
    expect(light(14)).toBe('warn');
    expect(light(1)).toBe('warn');
    expect(light(0)).toBe('bad');
    expect(light(-3)).toBe('bad');
    expect(light(null)).toBe('bad');
  });

  it('shows the worst light across public routes, a missing certificate as bad, and no light before they are read', () => {
    const routes = [route('a.example.net', true), route('b.example.net', true)];
    const light = (certificates: RouteCertificate[] | null) => waysModel({ status: null, tailscale: null, routes, certificates, now: NOW }).cert;
    expect(light([cert('a.example.net', 60), cert('b.example.net', 20)])).toBe('ok');
    expect(light([cert('a.example.net', 60), cert('b.example.net', 5)])).toBe('warn');
    expect(light([cert('a.example.net', 5)])).toBe('bad');
    expect(light(null)).toBeNull();
  });

  it('certLight treats an unreadable date as bad', () => {
    expect(certLight({ domain: 'x', issuer: '', notBefore: '', notAfter: 'soon' }, NOW)).toBe('bad');
    expect(certLight(undefined, NOW)).toBe('bad');
  });
});

describe('soonestExpiry and dayText', () => {
  it('picks the certificate that ends first and skips those without dates', () => {
    expect(soonestExpiry([cert('a', 40), cert('b', 9), cert('c', null)])?.domain).toBe('b');
    expect(soonestExpiry([cert('c', null)])).toBeNull();
    expect(soonestExpiry(null)).toBeNull();
  });
  it('writes the day, with the year only when it is not this year', () => {
    expect(dayText('2026-11-29T10:00:00Z', new Date('2026-11-01T00:00:00Z'))).toMatch(/^(28|29) Nov$/);
    expect(dayText('2027-01-29T10:00:00Z', new Date('2026-11-01T00:00:00Z'))).toMatch(/Jan 2027$/);
    expect(dayText('nope')).toBe('');
  });
});

describe('ringsModel and pucksOf', () => {
  const apps = [{ slug: 'drift', image: 'ghcr.io/jessevl/drift:1', icon: { hue: 'gray' } }, { slug: 'immich', image: 'immich', icon: { hue: 'yellow' } }];
  it('colours each route by its app, grey when the app is not installed', () => {
    const m = ringsModel([{ app: 'drift', public: false }, { app: 'immich', public: true }, { app: 'gone', public: false }], apps);
    expect(m.routes).toEqual([{ colour: 'drift', public: false }, { colour: 'yellow', public: true }, { colour: 'gray', public: false }]);
  });
  it('puts home-and-away routes on the inner path and public ones on the outer, the first of each in front', () => {
    const pucks = pucksOf({ routes: [{ colour: 'blue', public: false }, { colour: 'red', public: true }, { colour: 'green', public: false }] });
    const r = (p: { x: number; y: number }) => Math.hypot(p.x, p.y);
    const [first, second, ...rest] = pucks.filter((p) => !p.public);
    const [out, ...more] = pucks.filter((p) => p.public);
    expect(first && second && out && rest.length === 0 && more.length === 0).toBe(true);
    if (!first || !out) return;
    expect(r(first)).toBeLessThan(r(out));
    expect(first.x).toBeCloseTo(first.y);
    expect(first.x).toBeGreaterThan(0);
  });
  it('shows at most ten pucks inside and eight outside', () => {
    const many = (pub: boolean) => Array.from({ length: 20 }, () => ({ colour: 'blue' as const, public: pub }));
    expect(pucksOf({ routes: [...many(false), ...many(true)] })).toHaveLength(MAX_IN + MAX_OUT);
  });
});

describe.each([false, true])('drawing (dark: %s)', (dark) => {
  afterEach(() => vi.restoreAllMocks());

  it('draws every way without moving, open or off, at 72 by 56 and at 375 px', () => {
    for (const way of ['home', 'tailnet', 'public'] as const) {
      for (const m of [ways(), ways({ home: 'off', tailnet: 'off', public: 'off', cert: null })]) {
        expect(drawWay(fakeContext(), testFrame({ dark, w: 72, h: 56 }), way, m)).toBe(false);
        expect(drawWay(fakeContext(), testFrame({ dark, w: 375, h: 120, reduced: true }), way, m)).toBe(false);
      }
    }
  });

  it('draws the certificate light only on the public gate, and only while it is open', () => {
    const sphere = vi.spyOn(Clay.prototype, 'sphere');
    // The light's bead is the kit lamp's sphere, radius 0.06; trees, bushes and smoke use other sizes.
    const beads = () => sphere.mock.calls.filter((call) => call[3] === 0.06).length;
    drawWay(fakeContext(), testFrame({ dark, w: 72, h: 56 }), 'home', ways({ cert: 'warn' }));
    expect(beads()).toBe(0);
    drawWay(fakeContext(), testFrame({ dark, w: 72, h: 56 }), 'public', ways({ cert: 'warn' }));
    expect(beads()).toBe(1);
    sphere.mockClear();
    drawWay(fakeContext(), testFrame({ dark, w: 72, h: 56 }), 'public', ways({ cert: null }));
    expect(beads()).toBe(0);
    drawWay(fakeContext(), testFrame({ dark, w: 72, h: 56 }), 'public', ways({ public: 'off', cert: 'ok' }));
    expect(beads()).toBe(0);
  });

  it('draws the rings still, with and without routes, in a phone box and with reduced motion', () => {
    const routes = [{ colour: 'blue' as const, public: false }, { colour: 'red' as const, public: true }];
    // The first draw also measures the rings once to fit them; count from the second.
    drawRings(fakeContext(), testFrame({ dark, w: 700, h: 200 }), { routes: [] });
    const cyl = vi.spyOn(Clay.prototype, 'cyl');
    expect(drawRings(fakeContext(), testFrame({ dark, w: 700, h: 200 }), { routes: [] })).toBe(false);
    const bare = cyl.mock.calls.length;
    cyl.mockClear();
    expect(drawRings(fakeContext(), testFrame({ dark, w: 375, h: 56, reduced: true }), { routes })).toBe(false);
    // The two discs, the server's parts, and one puck per route.
    expect(cyl.mock.calls.length - bare).toBe(2);
  });
});

describe('the picture boxes', () => {
  it('are decoration, sized at once, and bring their canvas when it has loaded', async () => {
    const { container } = render(
      <>
        <WayPicture way="public" model={ways()} />
        <RingsPicture model={{ routes: [{ colour: 'blue', public: true }] }} className="h-[200px]" />
      </>,
    );
    const boxes = container.querySelectorAll('[aria-hidden="true"]');
    expect(boxes).toHaveLength(2);
    expect(boxes[0]).toHaveClass('h-[56px]', 'w-[72px]');
    expect(container.querySelector('[role="img"]')).toBeNull();
    await waitFor(() => expect(container.querySelectorAll('canvas')).toHaveLength(2));
  });
});
