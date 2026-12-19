/**
 * @file tailscaleStore.test.ts
 * @description The Tailscale store follows the install job until it ends and then re-reads the status; a failed job shows its error; sign-in keeps the link the server returned.
 */
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useTailscaleStore } from './tailscaleStore';

const job = (status: api.Job['status'], progress: number, error = ''): api.Job => ({ id: 'j1', kind: 'tailscale.install', resource: 'host:apt', actor: 'user:admin', status, progress, message: 'step', error, created: '', started: '', finished: '' });
const status = (state: string, extra: Partial<api.TailscaleStatus> = {}): api.TailscaleStatus => ({ installed: state !== 'NotInstalled', state, authURL: '', tailnet: '', name: '', https: false, certReady: false, devices: [], ...extra });

beforeEach(() => {
  vi.restoreAllMocks();
  useTailscaleStore.setState({ status: null, authURL: '', job: null, busy: false, error: null });
});

describe('tailscale store', () => {
  it('follows the install job to its end, then reads the status', async () => {
    vi.useFakeTimers();
    vi.spyOn(api, 'installTailscale').mockResolvedValue('j1');
    const get = vi.spyOn(api, 'getJob').mockResolvedValueOnce(job('running', 20)).mockResolvedValueOnce(job('succeeded', 100));
    vi.spyOn(api, 'getTailscale').mockResolvedValue(status('NeedsLogin'));
    const done = useTailscaleStore.getState().install();
    await vi.advanceTimersByTimeAsync(2000);
    await done;
    vi.useRealTimers();
    expect(get).toHaveBeenCalledTimes(2);
    expect(useTailscaleStore.getState()).toMatchObject({ busy: false, error: null, status: { state: 'NeedsLogin' } });
  });

  it('shows why a job failed', async () => {
    vi.spyOn(api, 'installTailscale').mockResolvedValue('j1');
    vi.spyOn(api, 'getJob').mockResolvedValue(job('failed', 30, 'apt-get failed'));
    vi.spyOn(api, 'getTailscale').mockResolvedValue(status('NotInstalled'));
    await useTailscaleStore.getState().install();
    expect(useTailscaleStore.getState().error).toBe('apt-get failed');
  });

  it('keeps the sign-in link', async () => {
    vi.spyOn(api, 'loginTailscale').mockResolvedValue({ authURL: 'https://login.tailscale.com/a/abc', state: 'NeedsLogin' });
    vi.spyOn(api, 'getTailscale').mockResolvedValue(status('NeedsLogin'));
    await useTailscaleStore.getState().signIn();
    expect(useTailscaleStore.getState().authURL).toBe('https://login.tailscale.com/a/abc');
  });
});
