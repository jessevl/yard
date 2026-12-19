/**
 * @file networkStore.test.ts
 * @description The certificates the Network screens read: loading keeps the answer, and a failed read keeps what was known instead of throwing.
 * Used by: the test run.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useNetworkStore } from './networkStore';

const CERT = { domain: 'vault.example.net', issuer: 'Let’s Encrypt', notBefore: '2026-10-01T00:00:00Z', notAfter: '2026-12-30T00:00:00Z' };

beforeEach(() => {
  vi.restoreAllMocks();
  useNetworkStore.setState({ certificates: null });
});

describe('loadCertificates', () => {
  it('starts unread, then keeps what the server sent', async () => {
    expect(useNetworkStore.getState().certificates).toBeNull();
    const get = vi.spyOn(api, 'getCertificates').mockResolvedValue([CERT]);
    await useNetworkStore.getState().loadCertificates();
    expect(get).toHaveBeenCalledTimes(1);
    expect(useNetworkStore.getState().certificates).toEqual([CERT]);
  });

  it('keeps the earlier answer when reading fails', async () => {
    useNetworkStore.setState({ certificates: [CERT] });
    vi.spyOn(api, 'getCertificates').mockRejectedValue(new Error('down'));
    await expect(useNetworkStore.getState().loadCertificates()).resolves.toBeUndefined();
    expect(useNetworkStore.getState().certificates).toEqual([CERT]);
  });
});
