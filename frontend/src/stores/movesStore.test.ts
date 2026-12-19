/**
 * @file movesStore.test.ts
 * @description The moves store follows the `moves` topic: a message is one whole move, a new one goes first and a known one is replaced in place; bare plans stay out of what screens list; actions put the server's answer in the list and say what went wrong in words.
 */
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Move } from '@/api';
import { move } from '@/lib/moveFixtures';
import { useMoves } from '@/lib/useMoves';
import { shownMoves, useMovesStore } from './movesStore';

const api = vi.hoisted(() => ({
  listMoves: vi.fn(),
  pauseMove: vi.fn(),
  resumeMove: vi.fn(),
  cancelMove: vi.fn(),
  topic: null as null | ((m: Move) => void),
  subscribeTopic: vi.fn(),
}));
api.subscribeTopic.mockImplementation((name: string, handler: (m: Move) => void) => {
  if (name === 'moves') api.topic = handler;
  return () => undefined;
});
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

beforeEach(() => {
  vi.clearAllMocks();
  api.topic = null;
  useMovesStore.setState({ moves: null, error: null, actionError: null });
});

describe('moves store', () => {
  it('loads the list and follows the moves topic', async () => {
    api.listMoves.mockResolvedValue([move({ id: 'a', state: 'running', progress: { bytes: 1, rate: 1, percent: 10, files: 1, etaSeconds: 60, updatedAt: '' } })]);
    const { result } = renderHook(() => useMoves());
    await act(async () => undefined);
    expect(result.current?.map((m) => m.id)).toEqual(['a']);
    expect(api.subscribeTopic).toHaveBeenCalledWith('moves', expect.any(Function));

    act(() => api.topic?.(move({ id: 'a', state: 'running', progress: { bytes: 5, rate: 1, percent: 42, files: 1, etaSeconds: 30, updatedAt: '' } })));
    expect(result.current?.[0]?.progress?.percent).toBe(42);

    act(() => api.topic?.(move({ id: 'b', state: 'queued' })));
    expect(result.current?.map((m) => m.id)).toEqual(['b', 'a']);

    act(() => api.topic?.(move({ id: 'a', state: 'done' })));
    expect(result.current?.find((m) => m.id === 'a')?.state).toBe('done');
  });

  it('keeps a bare plan out of what screens list', () => {
    act(() => useMovesStore.getState().apply(move({ id: 'p', state: 'planned' })));
    act(() => useMovesStore.getState().apply(move({ id: 'q', state: 'queued' })));
    expect(shownMoves(useMovesStore.getState().moves).map((m) => m.id)).toEqual(['q']);
  });

  it('puts the answer of an action in the list', async () => {
    useMovesStore.setState({ moves: [move({ id: 'a', state: 'running' })] });
    api.pauseMove.mockResolvedValue(move({ id: 'a', state: 'paused' }));
    expect(await useMovesStore.getState().pause('a')).toBe(true);
    expect(useMovesStore.getState().moves?.[0]?.state).toBe('paused');
  });

  it('says in words why an action failed', async () => {
    api.resumeMove.mockRejectedValue(new Error('x'));
    expect(await useMovesStore.getState().resume('a')).toBe(false);
    expect(useMovesStore.getState().actionError).toMatch(/could not continue the move/);
  });
});
