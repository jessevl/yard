/**
 * @file jobsApi.ts
 * @description Jobs, the long work a person waits on (deploys, redeploys, removal, app actions): the job record, its log as plain text or followed live over server-sent events, and cancel (contract: docs/api/jobs.md). Progress also arrives on the realtime topic `jobs/<id>`.
 * Used by: the jobs store and the deploy progress view, through `@/api`.
 */
import { pb } from './client';
import { SseParser } from './logStream';

type JobStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled';

export interface Job {
  id: string;
  kind: string;
  resource: string;
  status: JobStatus;
  progress: number;
  message: string;
  actor: string;
  error: string;
  created: string;
  started: string;
  finished: string;
}

/** True once a job can no longer change. */
export function isFinished(job: Pick<Job, 'status'>): boolean {
  return job.status === 'succeeded' || job.status === 'failed' || job.status === 'cancelled';
}

export async function getJob(id: string): Promise<Job> {
  return pb.send<Job>(`/api/yard/jobs/${encodeURIComponent(id)}`, { method: 'GET' });
}

export async function cancelJob(id: string): Promise<Job> {
  return pb.send<Job>(`/api/yard/jobs/${encodeURIComponent(id)}/cancel`, { method: 'POST' });
}

interface FollowJobOptions {
  /** One log line, as written (it starts with a UTC timestamp). */
  onLine: (line: string) => void;
  /** The job ended; the final job object comes with the stream's `end` event (null if the stream failed). */
  onEnd?: (job: Job | null) => void;
}

/** Follows a job's log from its first line until it ends or the returned function is called. EventSource cannot send the token, so this reads the stream with fetch. */
export function followJobLog(id: string, options: FollowJobOptions): () => void {
  const controller = new AbortController();
  const url = pb.buildURL(`/api/yard/jobs/${encodeURIComponent(id)}/log?follow=1`);
  let ended = false;
  const end = (job: Job | null) => {
    if (ended || controller.signal.aborted) return;
    ended = true;
    options.onEnd?.(job);
  };

  const run = async () => {
    const response = await fetch(url, { headers: { Authorization: pb.authStore.token, Accept: 'text/event-stream' }, signal: controller.signal });
    if (!response.ok || !response.body) {
      end(null);
      return;
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    const parser = new SseParser();
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      for (const event of parser.push(value)) {
        if (event.event === 'log') options.onLine(event.data);
        else if (event.event === 'end') {
          try {
            end(JSON.parse(event.data) as Job);
          } catch {
            end(null);
          }
        }
      }
    }
    end(null);
  };
  run().catch(() => end(null));
  return () => controller.abort();
}
