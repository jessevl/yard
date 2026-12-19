/**
 * @file routesSummary.test.ts
 * @description The three lines beside the rings: counts, the public names, and the one exception in words; a public twin is folded into its .local route.
 */
import { describe, expect, it } from 'vitest';
import type { Route } from '@/api';
import { summarise } from './routesSummary';

const r = (host: string, app: string, extra: Partial<Route> = {}): Route => ({ id: host, host, app, target: `${app}:80`, home: true, tailnet: true, public: false, forwardAuth: true, rateLimit: false, checklist: { appLogin: false, adminBlocked: false }, homeHttp: false, keyedDoors: false, problem: '', publicChecklist: { ready: false, items: [] }, ...extra });

describe('summarise', () => {
  it('counts Yard itself, and says everything signs in when it does', () => {
    const s = summarise([r('a.local', 'drift'), r('b.local', 'harbour')], true);
    expect(s.home.count).toBe(3);
    expect(s.signIn).toMatchObject({ locked: 3, total: 3, note: 'Everything signs in with Yard' });
    expect(s.internet).toMatchObject({ count: 0, note: 'nothing is open' });
  });

  it('names the one route that is open to the network, and the public names', () => {
    const s = summarise([r('jellyfin.local', 'jellyfin', { forwardAuth: false }), r('photos.example.net', 'immich', { public: true, forwardAuth: false })], true);
    expect(s.signIn).toMatchObject({ locked: 1, total: 3, note: 'Jellyfin is open to your network' });
    expect(s.internet).toMatchObject({ count: 1, note: 'photos.example.net' });
  });

  it('folds a public twin into its .local route', () => {
    const local = r('photos.local', 'immich');
    const twin = r('photos.example.net', 'immich', { public: true, forwardAuth: false });
    const s = summarise([local, twin], true);
    expect(s.home.count).toBe(2);
    expect(s.internet.count).toBe(1);
    expect(s.signIn.note).toBe('Immich uses its own login');
  });
});
