/**
 * @file useYardWorking.test.tsx
 * @description When Yard counts as busy: an app deploying, updating, removing or restarting; an app action in flight (and not once it failed or its job ended); a backup running; a host update or restart under way. Nothing else.
 * Used by: the test run.
 */
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import type { AppList, BackupsOverview, Job } from '@/api';
import { app, backups } from '@/pictures/yard/fixtures';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useJobsStore } from '@/stores/jobsStore';
import { useYardWorking } from './useYardWorking';

const list = (...apps: ReturnType<typeof app>[]) => ({ apps }) as unknown as AppList;
const job = (status: Job['status']) => ({ id: 'j1', status }) as Job;

beforeEach(() => {
  useAppsStore.setState({ list: list(app('a')) });
  useJobsStore.setState({ jobs: {}, actions: {} });
  useBackupsStore.setState({ overview: backups('succeeded') as BackupsOverview });
  useHostUpdatesStore.setState({ run: null });
});

const working = () => renderHook(() => useYardWorking()).result.current;

describe('useYardWorking', () => {
  it('is false when nothing runs', () => {
    expect(working()).toBe(false);
  });

  it.each(['deploying', 'updating', 'removing', 'restarting'] as const)('is true while an app is %s', (state) => {
    useAppsStore.setState({ list: list(app('a'), app('b', { state })) });
    expect(working()).toBe(true);
  });

  it('is false for a stopped or failed app', () => {
    useAppsStore.setState({ list: list(app('a', { state: 'stopped' }), app('b', { state: 'failed' })) });
    expect(working()).toBe(false);
  });

  it('is true while an app action is in flight, before and after its job starts', () => {
    useJobsStore.setState({ actions: { a: { action: 'restart', jobId: null, error: null } } });
    expect(working()).toBe(true);
    useJobsStore.setState({ actions: { a: { action: 'restart', jobId: 'j1', error: null } }, jobs: { j1: job('running') } });
    expect(working()).toBe(true);
  });

  it('is false once the action failed or its job finished', () => {
    useJobsStore.setState({ actions: { a: { action: 'restart', jobId: null, error: 'no' } } });
    expect(working()).toBe(false);
    useJobsStore.setState({ actions: { a: { action: 'restart', jobId: 'j1', error: null } }, jobs: { j1: job('failed') } });
    expect(working()).toBe(false);
  });

  it('is true while a backup runs', () => {
    useBackupsStore.setState({ overview: backups('running-flag') as BackupsOverview });
    expect(working()).toBe(true);
  });

  it('is true while a host update or restart is under way, and follows the store', () => {
    const { result } = renderHook(() => useYardWorking());
    expect(result.current).toBe(false);
    act(() => useHostUpdatesStore.setState({ run: { kind: 'restart', jobId: 'j' } }));
    expect(result.current).toBe(true);
    act(() => useHostUpdatesStore.setState({ run: null }));
    expect(result.current).toBe(false);
  });
});
