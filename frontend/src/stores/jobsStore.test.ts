/**
 * @file jobsStore.test.ts
 * @description Jobs the screen follows: an app action remembers its job under the app and clears when the job succeeds, a failed request is kept with its reason, and a late topic message never moves a finished job back to running.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job } from '@/api';
import { useJobsStore } from './jobsStore';

const api = vi.hoisted(() => ({ runAppAction: vi.fn(), getJob: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function job(patch: Partial<Job> = {}): Job {
  return { id: 'j1', kind: 'app.stop', resource: 'app:immich', status: 'running', progress: 0, message: '', actor: '', error: '', created: '', started: '', finished: '', ...patch };
}

beforeEach(() => {
  vi.clearAllMocks();
  useJobsStore.setState({ jobs: {}, actions: {} });
});

describe('jobs store', () => {
  it('remembers an action under the app and clears it when the job succeeds', async () => {
    api.runAppAction.mockResolvedValue({ jobId: 'j1', kind: 'app.stop', resource: 'app:immich' });
    api.getJob.mockResolvedValue(job());
    await useJobsStore.getState().runAction('immich', 'stop');
    expect(useJobsStore.getState().actions.immich).toEqual({ action: 'stop', jobId: 'j1', error: null });
    expect(useJobsStore.getState().jobs.j1?.status).toBe('running');

    useJobsStore.getState().applyJob(job({ status: 'succeeded', progress: 100 }));
    expect(useJobsStore.getState().actions.immich).toBeUndefined();
  });

  it('keeps a failed job’s action so the reason stays visible', async () => {
    api.runAppAction.mockResolvedValue({ jobId: 'j1', kind: 'app.stop', resource: 'app:immich' });
    api.getJob.mockResolvedValue(job());
    await useJobsStore.getState().runAction('immich', 'stop');
    useJobsStore.getState().applyJob(job({ status: 'failed', error: 'redis: still running' }));
    expect(useJobsStore.getState().actions.immich?.jobId).toBe('j1');
    expect(useJobsStore.getState().jobs.j1?.error).toBe('redis: still running');
  });

  it('keeps the request error when no job started, and clears on dismiss', async () => {
    api.runAppAction.mockRejectedValue(new Error('offline'));
    await useJobsStore.getState().runAction('immich', 'restart');
    expect(useJobsStore.getState().actions.immich).toMatchObject({ jobId: null, error: expect.stringContaining('restart') });
    useJobsStore.getState().clearAction('immich');
    expect(useJobsStore.getState().actions.immich).toBeUndefined();
  });

  it('ignores a late running message for a finished job', () => {
    useJobsStore.getState().applyJob(job({ status: 'succeeded' }));
    useJobsStore.getState().applyJob(job({ status: 'running' }));
    expect(useJobsStore.getState().jobs.j1?.status).toBe('succeeded');
  });
});
