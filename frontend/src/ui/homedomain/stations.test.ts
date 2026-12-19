/**
 * @file stations.test.ts
 * @description The stations of a saved home domain: which are done, which Yard is working on, which wait for the person, the cards that follow, the headline chip, and the detect and re-check calls tolerating a server without them.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { checkHomeDomain, detectHomeProvider, type HomeDomainStatus } from '@/api';
import { pb } from '@/api/client';
import { headlineOf, stationsOf, todosOf } from './stations';

const BASE = {
  configured: true, domain: 'home.example.com', provider: 'cloudflare', providerLabel: 'Cloudflare', credentialsSet: true,
  apps: [{ app: 'yard', host: 'orchard.home.example.com' }],
  cert: { state: 'production', staging: false, issuer: '', validUntil: '2027-03-03T10:00:00Z', error: '' },
  record: { state: 'ok', error: '', value: '192.168.1.5', checkedAt: '', publicResolves: true, routerResolves: true, rebindingHint: '', nameProblems: [], nameHint: '', parentWildcard: '', cacheNote: '', manual: null },
  tailscale: { running: true, route: '192.168.1.5/32', advertised: true, approved: true, adminUrl: '', error: '' },
  hideHomeHttp: true, hideCATrust: true, error: '', appsPending: [],
} as unknown as HomeDomainStatus;
const states = (st: HomeDomainStatus) => stationsOf(st).map((s) => s.state);

afterEach(() => vi.restoreAllMocks());

describe('stationsOf', () => {
  it('is all done when everything is green', () => {
    expect(states(BASE)).toEqual(['done', 'done', 'done', 'done', 'done']);
    expect(headlineOf(BASE)).toMatchObject({ tone: 'ok', word: 'Working at home and away' });
  });

  it('is only waiting on Yard right after saving, with later stations not started', () => {
    const fresh = { ...BASE, cert: { ...BASE.cert, state: 'none', validUntil: '' }, record: { ...BASE.record, state: 'pending', publicResolves: false, routerResolves: false }, tailscale: { ...BASE.tailscale, running: false, advertised: false, approved: false }, appsPending: [{ app: 'drift', name: 'Drift' }] } as HomeDomainStatus;
    expect(states(fresh)).toEqual(['busy', 'idle', 'idle', 'idle', 'idle']);
    expect(headlineOf(fresh)).toMatchObject({ tone: 'info', word: 'Getting ready · 0 of 5 done' });
    expect(todosOf(fresh).map((t) => [t.id, t.who])).toEqual([['address', 'yard']]);
  });

  it('turns a blocked router and an unapproved route into the person’s turn', () => {
    const st = { ...BASE, record: { ...BASE.record, routerResolves: false }, tailscale: { ...BASE.tailscale, approved: false }, appsPending: [{ app: 'drift', name: 'Drift' }] } as HomeDomainStatus;
    expect(states(st)).toEqual(['done', 'done', 'you', 'you', 'idle']);
    expect(headlineOf(st).word).toBe('2 things to do');
    expect(todosOf(st).map((t) => t.title)).toEqual(['Your turn: let your router hand out the name', 'Your turn: approve in Tailscale']);
  });

  it('makes moving the apps the last station and names what waits', () => {
    const st = { ...BASE, appsPending: [{ app: 'drift', name: 'Drift' }, { app: 'harbour', name: 'Harbour' }] } as HomeDomainStatus;
    const apps = stationsOf(st)[4];
    expect(apps).toMatchObject({ state: 'you', sub: 'Drift, Harbour waiting' });
    expect(headlineOf(st).word).toBe('1 thing to do');
  });

  it('leaves Tailscale optional: not connected is not a thing to do', () => {
    const st = { ...BASE, tailscale: { ...BASE.tailscale, running: false, advertised: false, approved: false } } as HomeDomainStatus;
    expect(states(st)).toEqual(['done', 'done', 'done', 'idle', 'done']);
    expect(headlineOf(st)).toMatchObject({ tone: 'ok', word: 'Working at home' });
  });

  it('asks the person for the record when the provider cannot write it, and for a failed certificate', () => {
    const manual = { ...BASE, cert: { ...BASE.cert, state: 'none' }, record: { ...BASE.record, state: 'manual', publicResolves: false, manual: { name: '*.home.example.com', type: 'A', value: '192.168.1.5' } } } as HomeDomainStatus;
    expect(todosOf(manual)[0]).toMatchObject({ id: 'address', who: 'you' });
    const failed = { ...BASE, cert: { ...BASE.cert, state: 'error', error: 'rate limited' } } as HomeDomainStatus;
    expect(todosOf(failed)[0]).toMatchObject({ id: 'cert', who: 'you', body: 'rate limited' });
  });
});

describe('detect and check', () => {
  it('detect answers null when the server cannot (404), so the picker shows', async () => {
    vi.spyOn(pb, 'send').mockRejectedValue({ status: 404 });
    expect(await detectHomeProvider('example.com')).toBeNull();
  });

  it('detect passes the domain encoded and fills missing fields', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ provider: 'desec' });
    expect(await detectHomeProvider('a b.com')).toEqual({ provider: 'desec', nameservers: [] });
    expect(send).toHaveBeenCalledWith('/api/yard/network/home-domain/detect?domain=a%20b.com', { method: 'GET' });
  });

  it('check returns null on 404 and rethrows other errors', async () => {
    const send = vi.spyOn(pb, 'send').mockRejectedValueOnce({ status: 404 });
    expect(await checkHomeDomain()).toBeNull();
    send.mockRejectedValueOnce({ status: 500 });
    await expect(checkHomeDomain()).rejects.toMatchObject({ status: 500 });
    send.mockResolvedValueOnce({ homeDomain: BASE });
    expect(await checkHomeDomain()).toBe(BASE);
  });
});
