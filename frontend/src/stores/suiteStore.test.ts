/**
 * @file suiteStore.test.ts
 * @description The address a suite app is opened at: the route's name under the home domain when the server gives one, else its .local name, else the name Yard gives at install; an app without an address; and an install whose answer got lost.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({ listSuite: vi.fn(), getClaimLink: vi.fn(), getIdentity: vi.fn(), listAppRoutes: vi.fn(), installSuiteApp: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

import { ClientResponseError } from 'pocketbase';
import { suiteAddress, useSuiteStore, withoutAddress } from './suiteStore';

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

  it('knows an app without an address only once the routes were read', async () => {
    expect(withoutAddress('drift', useSuiteStore.getState())).toBe(false);
    api.listAppRoutes.mockResolvedValue({ yardHost: 'yard.local', routes: [{ id: 'r', host: 'harbour.local', app: 'harbour' }] });
    await useSuiteStore.getState().load();
    expect(withoutAddress('drift', useSuiteStore.getState())).toBe(true);
    expect(withoutAddress('harbour', useSuiteStore.getState())).toBe(false);
  });
});

describe('an install that gets no answer', () => {
  const lost = () => new ClientResponseError({ status: 0 });
  beforeEach(() => {
    vi.useFakeTimers();
    vi.clearAllMocks();
    useSuiteStore.getState().reset();
    api.getIdentity.mockResolvedValue(null);
    api.listAppRoutes.mockResolvedValue({ yardHost: 'yard.local', routes: [] });
  });
  afterEach(() => vi.useRealTimers());
  const install = async () => {
    const result = useSuiteStore.getState().install('drift');
    await vi.runAllTimersAsync();
    return result;
  };

  it('is sent once more when Yard did not start it', async () => {
    api.listSuite.mockResolvedValue([]);
    api.installSuiteApp.mockRejectedValueOnce(lost()).mockResolvedValue({});
    expect(await install()).toBe(true);
    expect(api.installSuiteApp).toHaveBeenCalledTimes(2);
  });

  it('is not sent again when Yard started it', async () => {
    api.listSuite.mockResolvedValue([{ id: 'drift', installed: true, claim: 'pending' }]);
    api.installSuiteApp.mockRejectedValueOnce(lost());
    expect(await install()).toBe(true);
    expect(api.installSuiteApp).toHaveBeenCalledTimes(1);
  });

  it('is not repeated when Yard refused it', async () => {
    api.listSuite.mockResolvedValue([]);
    api.installSuiteApp.mockRejectedValue(new ClientResponseError({ status: 422, response: { message: 'No.' } }));
    expect(await install()).toBe(false);
    expect(api.installSuiteApp).toHaveBeenCalledTimes(1);
  });
});
