/**
 * @file suiteStore.test.ts
 * @description The address a suite app is opened at: the route's name under the home domain when the server gives one, else its .local name, else the name Yard gives at install.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ listSuite: vi.fn(), getClaimLink: vi.fn(), getIdentity: vi.fn(), listAppRoutes: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

import { suiteAddress, useSuiteStore } from './suiteStore';

describe('suite addresses', () => {
  beforeEach(() => {
    useSuiteStore.getState().reset();
    api.listSuite.mockResolvedValue([]);
    api.getIdentity.mockResolvedValue(null);
  });

  it('puts the domain name first when the route has one', async () => {
    api.listAppRoutes.mockResolvedValue({ yardHost: 'yard.local', routes: [{ id: 'r', host: 'drift.local', domainHost: 'drift.home.example.com', app: 'drift' }] });
    await useSuiteStore.getState().load();
    expect(suiteAddress('drift', useSuiteStore.getState().hosts)).toBe('https://drift.home.example.com');
  });

  it('keeps the .local name without a home domain', async () => {
    api.listAppRoutes.mockResolvedValue({ yardHost: 'yard.local', routes: [{ id: 'r', host: 'drift.local', app: 'drift' }] });
    await useSuiteStore.getState().load();
    expect(suiteAddress('drift', useSuiteStore.getState().hosts)).toBe('https://drift.local');
  });
});
