/**
 * @file authApi.test.ts
 * @description The auth calls against a stubbed fetch: sign-in sends the three parts and keeps the token, a 401 anywhere clears it, and sign-out clears it even when the server has no sign-out yet (404) or fails.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { pb } from './client';
import { getMe, login, logout } from './authApi';

function answer(status: number, body: unknown) {
  return vi.fn().mockImplementation(async () => new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } }));
}

beforeEach(() => pb.authStore.clear());
afterEach(() => vi.unstubAllGlobals());

describe('auth api', () => {
  it('signs in with name, password and code, and keeps the token', async () => {
    const fetch = answer(200, { token: 'tok', record: { id: 'u1', collectionId: 'c', collectionName: 'users' } });
    vi.stubGlobal('fetch', fetch);
    await login({ name: 'jelle', password: 'pw pw pw pw', code: '123456' });
    expect(pb.authStore.token).toBe('tok');
    const [url, init] = fetch.mock.calls[0] as [string, RequestInit];
    expect(url).toContain('/api/yard/auth/login');
    expect(JSON.parse(String(init.body))).toEqual({ name: 'jelle', password: 'pw pw pw pw', code: '123456' });
  });

  it('clears the token on a 401', async () => {
    pb.authStore.save('tok', null);
    vi.stubGlobal('fetch', answer(401, { status: 401, message: 'The request requires valid record authorization token.' }));
    await expect(getMe()).rejects.toMatchObject({ status: 401 });
    expect(pb.authStore.token).toBe('');
  });

  it('treats a 404 on sign-out as signed out and clears the token', async () => {
    pb.authStore.save('tok', null);
    vi.stubGlobal('fetch', answer(404, { status: 404, message: 'Not found.' }));
    await expect(logout()).resolves.toBeUndefined();
    expect(pb.authStore.token).toBe('');
  });

  it('clears the token on sign-out even when the server fails, and reports the failure', async () => {
    pb.authStore.save('tok', null);
    vi.stubGlobal('fetch', answer(500, { status: 500, message: 'Something went wrong.' }));
    await expect(logout()).rejects.toMatchObject({ status: 500 });
    expect(pb.authStore.token).toBe('');
  });
});
