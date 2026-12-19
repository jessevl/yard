/**
 * @file publicModel.test.ts
 * @description The public stations and the page's mode: what is done, being worked on and the person's turn; a no from inside is not the person's turn before the router step.
 */
import { describe, expect, it } from 'vitest';
import type { PublicStatus, Route } from '@/api';
import { modeOf, nextFor, stationsFor, statesOf } from './publicModel';

const status = (over: Partial<{ name: string; cert: string; router: string; reach: string }> = {}): PublicStatus => ({
  name: { state: (over.name ?? 'ok') as 'ok', detail: 'blog points at 203.0.113.9.' },
  certificate: { state: (over.cert ?? 'issued') as 'issued', method: 'dns-01', detail: 'Valid until 3 Mar 2027.' },
  router: { state: (over.router ?? 'unknown') as 'ok', detail: '' },
  reachable: { state: (over.reach ?? 'unknown') as 'yes', detail: '' },
  checkedAt: '',
});
const route = (host: string, s?: PublicStatus): Route => ({ id: host, host, app: 'jellyfin', target: 'j:80', home: true, tailnet: true, public: true, forwardAuth: false, rateLimit: false, checklist: { appLogin: true, adminBlocked: true }, homeHttp: false, keyedDoors: false, problem: '', publicChecklist: { ready: true, items: [] }, publicStatus: s });

describe('public stations', () => {
  it('makes the router the person’s turn once the name and certificate are done', () => {
    expect(statesOf(status())).toEqual({ name: 'done', cert: 'done', router: 'you', reachable: 'idle' });
    expect(statesOf(status({ cert: 'pending' }))).toEqual({ name: 'done', cert: 'busy', router: 'idle', reachable: 'idle' });
    expect(statesOf(status({ name: 'manual' })).name).toBe('you');
  });

  it('does not make a no from inside the person’s turn before the router is done', () => {
    expect(statesOf(status({ reach: 'no' })).reachable).toBe('idle');
    expect(statesOf(status({ router: 'ok', reach: 'no' })).reachable).toBe('you');
  });

  it('words the stations for one route and for several', () => {
    const one = stationsFor([route('a.example.net', status())], [443]);
    expect(one.map((s) => [s.label, s.state])).toEqual([['Name', 'done'], ['Certificate', 'done'], ['Router', 'you'], ['Reachable', 'idle']]);
    expect(one[1]?.sub).toBe('Until 3 Mar 2027');
    expect(one[2]?.sub).toBe('Forward port 443');
    const open = status({ router: 'ok', reach: 'yes' });
    const two = stationsFor([route('a.example.net', open), route('b.example.net', open)], [443]);
    expect(two[0]?.sub).toBe('2 names, at your home');
    expect(two[2]?.sub).toBe('Port 443 forwarded');
  });

  it('tells the page its mode and what is next', () => {
    expect(modeOf([])).toBe('off');
    expect(modeOf([route('a', status())])).toBe('opening');
    expect(modeOf([route('a', status({ router: 'ok', reach: 'yes' }))])).toBe('open');
    expect(nextFor(route('a', status()), [443])).toMatchObject({ id: 'router', who: 'you' });
    expect(nextFor(route('a', status({ cert: 'pending' })), [443])).toMatchObject({ id: 'cert', who: 'yard' });
    expect(nextFor(route('a', status({ router: 'ok' })), [443])).toBeNull();
    expect(nextFor(route('a'), [443])).toMatchObject({ id: 'name', who: 'yard' });
  });
});
