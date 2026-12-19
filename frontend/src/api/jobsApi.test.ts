/**
 * @file jobsApi.test.ts
 * @description Following a job's log: lines arrive as the stream writes them, the `end` event hands over the finished job, a failed request ends with null, and finished states are told apart from running ones.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { pb } from './client';
import { followJobLog, isFinished, type Job } from './jobsApi';

const job: Job = { id: 'j1', kind: 'app.deploy', resource: 'app:x', status: 'succeeded', progress: 100, message: '', actor: '', error: '', created: '', started: '', finished: '' };

function stream(text: string, status = 200) {
  const chunks = [text.slice(0, 20), text.slice(20)];
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(new TextEncoder().encode(chunk));
      controller.close();
    },
  });
  return vi.fn().mockResolvedValue(new Response(status === 200 ? body : null, { status }));
}

beforeEach(() => pb.authStore.save('tok', null));
afterEach(() => {
  pb.authStore.clear();
  vi.unstubAllGlobals();
});

describe('followJobLog', () => {
  it('delivers lines in order and the final job', async () => {
    const fetch = stream(`event: log\ndata: 2026-10-22T09:14:02Z pulling\n\nevent: log\ndata: 2026-10-22T09:14:03Z starting\n\nevent: end\ndata: ${JSON.stringify(job)}\n\n`);
    vi.stubGlobal('fetch', fetch);
    const lines: string[] = [];
    const ended = await new Promise<Job | null>((resolve) => followJobLog('j1', { onLine: (l) => lines.push(l), onEnd: resolve }));
    expect(lines).toEqual(['2026-10-22T09:14:02Z pulling', '2026-10-22T09:14:03Z starting']);
    expect(ended?.status).toBe('succeeded');
    const [url, init] = fetch.mock.calls[0] as [string, RequestInit];
    expect(url).toContain('/api/yard/jobs/j1/log?follow=1');
    expect((init.headers as Record<string, string>).Authorization).toBe('tok');
  });

  it('ends with null when the request fails', async () => {
    vi.stubGlobal('fetch', stream('', 404));
    const ended = await new Promise<Job | null>((resolve) => followJobLog('nope', { onLine: () => undefined, onEnd: resolve }));
    expect(ended).toBeNull();
  });

  it('says whether a job is over', () => {
    expect(isFinished({ status: 'running' })).toBe(false);
    expect(isFinished({ status: 'failed' })).toBe(true);
    expect(isFinished({ status: 'cancelled' })).toBe(true);
  });
});
