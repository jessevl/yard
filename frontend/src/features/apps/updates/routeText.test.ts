/**
 * @file routeText.test.ts
 * @description Where Open goes (one function for every Open): a working route first, else the published web port on the host Yard is opened on, else nothing.
 */
import { describe, expect, it } from 'vitest';
import type { App, AppRoute } from '@/api';
import { openAddress, openTarget, routeWorks } from './routeText';

const app = (published: boolean, loopback = false): Pick<App, 'webPort' | 'containers'> =>
  ({ webPort: 9926, containers: published ? [{ ports: [{ public: 9926, private: 9000, proto: 'tcp', loopback }] }] : [] }) as unknown as Pick<App, 'webPort' | 'containers'>;
const route = (extra: Partial<AppRoute> = {}): AppRoute => ({ id: 'r', host: 'mealie3.local', app: 'mealie3', target: '', home: true, tailnet: false, public: false, problem: '', ...extra });
const ready = { proxyRunning: true, namesReady: true };

describe('openAddress', () => {
  it('goes to a route that works', () => {
    expect(openAddress(app(true), [route()], ready, 'orchard.local')).toBe('https://mealie3.local');
  });
  it('goes to the published port when the .local names were never set up', () => {
    expect(openAddress(app(true), [route()], { proxyRunning: false, namesReady: false }, '192.168.1.20')).toBe('http://192.168.1.20:9926');
    expect(openAddress(app(true), [route()], { proxyRunning: true, namesReady: false }, '192.168.1.20')).toBe('http://192.168.1.20:9926');
  });
  it('goes to the port when the route has a problem', () => {
    expect(openAddress(app(true), [route({ problem: 'no address' })], ready, 'h')).toBe('http://h:9926');
  });
  it('trusts a route when the network state is not known yet', () => {
    expect(openAddress(app(true), [route()], null, 'h')).toBe('https://mealie3.local');
  });
  it('prefers a home name, and a domain route works without published names', () => {
    const names = { proxyRunning: true, namesReady: false };
    expect(openAddress(app(false), [route(), route({ host: 'mealie.example.org', home: false, public: true })], names, 'h')).toBe('https://mealie.example.org');
  });
  it('goes to the port with no route at all', () => {
    expect(openAddress(app(true), undefined, ready, 'h')).toBe('http://h:9926');
    expect(openTarget(app(true), [], ready, 'h')).toMatchObject({ label: ':9926', port: 9926 });
  });
  it('has nowhere to go for a port published on loopback only, or none', () => {
    expect(openAddress(app(true, true), [], ready, 'h')).toBeNull();
    expect(openAddress(app(false), [], ready, 'h')).toBeNull();
  });
});

describe('routeWorks', () => {
  it('needs the proxy for any name', () => {
    expect(routeWorks(route({ host: 'a.example.org' }), { proxyRunning: false, namesReady: true })).toBe(false);
  });
});

describe('the home domain name', () => {
  it('opens the domain name first, and it works while the .local names are not published', () => {
    const r = route({ domainHost: 'mealie3.home.example.com' });
    expect(openAddress(app(true), [r], { proxyRunning: true, namesReady: false }, 'h')).toBe('https://mealie3.home.example.com');
    expect(openTarget(app(true), [r], ready, 'h')).toMatchObject({ label: 'mealie3.home.example.com' });
  });
});
