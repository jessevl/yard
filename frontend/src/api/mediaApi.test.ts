/**
 * @file mediaApi.test.ts
 * @description The media client: the paths and bodies it sends, and that each job-starting call answers with the job's id.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { pb } from './client';
import { getMediaApp, resetMediaPassword, revealMediaKey, rotateMediaKey, setupMedia } from './mediaApi';

beforeEach(() => pb.authStore.save('tok', null));
afterEach(() => {
  pb.authStore.clear();
  vi.restoreAllMocks();
});

describe('mediaApi', () => {
  it('posts the setup as the contract has it', async () => {
    const answer = { jobs: [{ app: 'sabnzbd', jobId: 'j1' }] };
    const send = vi.spyOn(pb, 'send').mockResolvedValue(answer);
    const body = { apps: ['sabnzbd'], user: 'jelle', password: 'correct horse' };
    expect(await setupMedia(body)).toEqual(answer);
    expect(send).toHaveBeenCalledWith('/api/yard/media/setup', { method: 'POST', body });
  });

  it('reads one app', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ user: 'jelle', apiKey: '••••3f9a' });
    expect((await getMediaApp('sabnzbd')).apiKey).toBe('••••3f9a');
    expect(send).toHaveBeenCalledWith('/api/yard/media/sabnzbd', { method: 'GET' });
  });

  it('resets a password and rotates a key, each returning a job id', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ job: { id: 'j9' } });
    expect(await resetMediaPassword('sabnzbd', 'a long password')).toBe('j9');
    expect(send).toHaveBeenLastCalledWith('/api/yard/media/sabnzbd/password', { method: 'POST', body: { password: 'a long password' } });
    expect(await rotateMediaKey('sabnzbd')).toBe('j9');
    expect(send).toHaveBeenLastCalledWith('/api/yard/media/sabnzbd/key/rotate', { method: 'POST' });
  });

  it('reveals the key once', async () => {
    const send = vi.spyOn(pb, 'send').mockResolvedValue({ apiKey: 'abcd1234' });
    expect(await revealMediaKey('sabnzbd')).toBe('abcd1234');
    expect(send).toHaveBeenCalledWith('/api/yard/media/sabnzbd/key/reveal', { method: 'POST' });
  });
});
