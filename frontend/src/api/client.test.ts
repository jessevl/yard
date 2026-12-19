/**
 * @file client.test.ts
 * @description Tests the 401 rule with SDK 0.29: a 401 signs the app out; other errors keep the session.
 * Used by: Vitest.
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { pb } from './client';

afterEach(() => {
  vi.restoreAllMocks();
  pb.authStore.clear();
});

function answer(status: number) {
  vi.spyOn(globalThis, 'fetch').mockResolvedValue(
    new Response(JSON.stringify({ message: 'x' }), { status, headers: { 'Content-Type': 'application/json' } }),
  );
}

describe('401 handling', () => {
  it('clears the session', async () => {
    pb.authStore.save('token-1', { id: 'u1', collectionName: 'users' } as never);
    answer(401);
    await expect(pb.send('/api/anything', { method: 'GET' })).rejects.toMatchObject({ status: 401 });
    expect(pb.authStore.token).toBe('');
  });

  it('keeps the session on a 403', async () => {
    pb.authStore.save('token-1', { id: 'u1', collectionName: 'users' } as never);
    answer(403);
    await expect(pb.send('/api/anything', { method: 'GET' })).rejects.toMatchObject({ status: 403 });
    expect(pb.authStore.token).toBe('token-1');
  });
});
