/**
 * @file stamp.test.tsx
 * @description The certificate stamp: a renewal is a `notBefore` newer than the one this browser saw; a first sight only records; the flash plays once for 600 ms (not with reduced motion) and the new dates are recorded after it is first drawn, so it does not come twice.
 * Used by: the test run.
 */
import { act, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { RouteCertificate } from '@/api';
import { Clay } from '@frameer/clay/clay';
import { fakeContext, testFrame } from '@/pictures/kit/test/fakeContext';
import { useNetworkStore } from '@/stores/networkStore';
import { drawWay } from './drawWays';
import { WayPicture } from './index';
import type { WaysModel } from './model';
import { CERT_SEEN_KEY, STAMP_MS, readSeen, recordSeen, renewedSince } from './stamp';

const cert = (domain: string, notBefore: string): RouteCertificate => ({ domain, issuer: 'x', notBefore, notAfter: '2027-01-29T00:00:00Z' });
const OLD = '2026-08-01T00:00:00Z';
const NEW = '2026-10-30T00:00:00Z';
const ways: WaysModel = { home: 'on', tailnet: 'on', public: 'on', cert: 'ok' };

beforeEach(() => window.localStorage.clear());
afterEach(() => {
  vi.restoreAllMocks();
  act(() => useNetworkStore.setState({ certificates: null }));
});

describe('renewedSince', () => {
  it('is true only for a notBefore newer than the one seen', () => {
    expect(renewedSince([cert('a.net', NEW)], { 'a.net': OLD })).toBe(true);
    expect(renewedSince([cert('a.net', OLD)], { 'a.net': OLD })).toBe(false);
    expect(renewedSince([cert('a.net', OLD)], { 'a.net': NEW })).toBe(false);
  });
  it('is not a renewal the first time a domain is seen, or with no date or no certificates', () => {
    expect(renewedSince([cert('a.net', NEW)], {})).toBe(false);
    expect(renewedSince([cert('a.net', '')], { 'a.net': OLD })).toBe(false);
    expect(renewedSince(null, { 'a.net': OLD })).toBe(false);
  });
});

describe('the stored map', () => {
  it('records every dated certificate and keeps the others', () => {
    window.localStorage.setItem(CERT_SEEN_KEY, JSON.stringify({ 'b.net': OLD }));
    recordSeen([cert('a.net', NEW), cert('c.net', '')]);
    expect(readSeen()).toEqual({ 'b.net': OLD, 'a.net': NEW });
  });
  it('reads garbage as nothing seen', () => {
    window.localStorage.setItem(CERT_SEEN_KEY, '[1,2');
    expect(readSeen()).toEqual({});
    window.localStorage.setItem(CERT_SEEN_KEY, '[1]');
    expect(readSeen()).toEqual({});
  });
});

describe('the gate light flash', () => {
  it('swells for 600 ms from its start, then is still; not on other ways, not with reduced motion', () => {
    const glow = vi.spyOn(Clay.prototype, 'glow');
    const f = (now: number, reduced = false) => testFrame({ now, w: 72, h: 56, reduced });
    expect(drawWay(fakeContext(), f(300), 'public', ways, 0)).toBe(true);
    expect(drawWay(fakeContext(), f(STAMP_MS + 1), 'public', ways, 0)).toBe(false);
    expect(drawWay(fakeContext(), f(300, true), 'public', ways, 0)).toBe(false);
    expect(drawWay(fakeContext(), f(300), 'home', ways, 0)).toBe(false);
    expect(drawWay(fakeContext(), f(300), 'public', ways)).toBe(false);
    expect(glow.mock.calls.length).toBeGreaterThan(0);
  });

  it('records the new date after the picture is first drawn, so the next visit stays still', async () => {
    window.localStorage.setItem(CERT_SEEN_KEY, JSON.stringify({ 'a.net': OLD }));
    act(() => useNetworkStore.setState({ certificates: [cert('a.net', NEW)] }));
    const first = render(<WayPicture way="public" model={ways} />);
    await waitFor(() => expect(first.container.querySelector('canvas')).not.toBeNull());
    await waitFor(() => expect(readSeen()['a.net']).toBe(NEW));
    first.unmount();
    expect(renewedSince([cert('a.net', NEW)], readSeen())).toBe(false);
  });
});
