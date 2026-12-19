/**
 * @file yearStore.test.ts
 * @description The year store reads the year once through the API and keeps an error when the read fails.
 * Used by: the test run.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BoxYear } from '@/api';
import { useYearStore } from './yearStore';

const api = vi.hoisted(() => ({ getYear: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const year: BoxYear = { year: 2026, daysUp: 10, restarts: 0, updates: { apps: 1, host: 0 }, backups: { ok: 1, failed: 0 }, apps: { total: 1, added: 0 } };

beforeEach(() => {
  api.getYear.mockReset();
  useYearStore.setState({ year: null, loading: false, error: null });
});

describe('yearStore', () => {
  it('loads the asked year', async () => {
    api.getYear.mockResolvedValue(year);
    await useYearStore.getState().load(2026);
    expect(api.getYear).toHaveBeenCalledWith(2026);
    expect(useYearStore.getState()).toMatchObject({ year, loading: false, error: null });
  });

  it('keeps an error and no year when the read fails', async () => {
    api.getYear.mockRejectedValue(new Error('no'));
    await useYearStore.getState().load();
    expect(useYearStore.getState().year).toBeNull();
    expect(useYearStore.getState().error).toBeTruthy();
  });
});
