/**
 * @file logStream.ts
 * @description Following an app's log live over `/apps/{slug}/logs/stream` (server-sent events). EventSource cannot send the Authorization header, so the stream is read with fetch and parsed here: `SseParser` turns text chunks into events (pure, so it is tested on its own), and `followLogs` hands each `log` event's line to the caller until it aborts.
 * Used by: the Logs tab and the Logs page, through `@/api`.
 */
import type { LogLine } from './appsApi';
import { pb } from './client';

export interface SseEvent {
  event: string;
  data: string;
}

/** An incremental parser of the text/event-stream format: chunks may split lines and events anywhere. */
export class SseParser {
  private buffer = '';
  private event = '';
  private data: string[] = [];

  /** Feeds a chunk and returns the events it completed. */
  push(chunk: string): SseEvent[] {
    this.buffer += chunk;
    const out: SseEvent[] = [];
    let newline = this.buffer.search(/\r\n|\r|\n/);
    while (newline >= 0) {
      const line = this.buffer.slice(0, newline);
      const width = this.buffer.startsWith('\r\n', newline) ? 2 : 1;
      // A lone \r at the very end may be the first half of \r\n: wait for the next chunk.
      if (this.buffer[newline] === '\r' && width === 1 && newline === this.buffer.length - 1) break;
      this.buffer = this.buffer.slice(newline + width);
      const event = this.line(line);
      if (event) out.push(event);
      newline = this.buffer.search(/\r\n|\r|\n/);
    }
    return out;
  }

  private line(line: string): SseEvent | null {
    if (line === '') {
      if (this.data.length === 0) {
        this.event = '';
        return null;
      }
      const event = { event: this.event || 'message', data: this.data.join('\n') };
      this.event = '';
      this.data = [];
      return event;
    }
    // Comments (": ping") keep the connection alive and carry nothing.
    if (line.startsWith(':')) return null;
    const colon = line.indexOf(':');
    const field = colon < 0 ? line : line.slice(0, colon);
    let value = colon < 0 ? '' : line.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') this.event = value;
    else if (field === 'data') this.data.push(value);
    return null;
  }
}

/** Parses one `log` event's data; null for anything that is not a log line. */
export function parseLogEvent(event: SseEvent): LogLine | null {
  if (event.event !== 'log') return null;
  try {
    const line = JSON.parse(event.data) as Partial<LogLine>;
    if (typeof line.text !== 'string' || typeof line.time !== 'string') return null;
    return { time: line.time, text: line.text, stream: line.stream === 'stderr' ? 'stderr' : 'stdout', container: line.container ?? '', service: line.service ?? '' };
  } catch {
    return null;
  }
}

interface FollowOptions {
  service?: string;
  /** Start from this time (RFC 3339), so the stream closes the gap after the tail. */
  since?: string;
  onLine: (line: LogLine) => void;
  /** The stream ended or failed: the HTTP status, or 0 for a network failure or a normal end. */
  onEnd?: (status: number) => void;
}

/** Follows an app's log until the returned function is called. */
export function followLogs(slug: string, options: FollowOptions): () => void {
  const controller = new AbortController();
  const params = new URLSearchParams();
  if (options.service) params.set('service', options.service);
  if (options.since) params.set('since', options.since);
  const url = pb.buildURL(`/api/yard/apps/${encodeURIComponent(slug)}/logs/stream${params.size ? `?${params}` : ''}`);

  const run = async () => {
    const response = await fetch(url, { headers: { Authorization: pb.authStore.token, Accept: 'text/event-stream' }, signal: controller.signal });
    if (!response.ok || !response.body) {
      options.onEnd?.(response.status);
      return;
    }
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    const parser = new SseParser();
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      for (const event of parser.push(value)) {
        const line = parseLogEvent(event);
        if (line) options.onLine(line);
      }
    }
    options.onEnd?.(0);
  };
  run().catch(() => {
    if (!controller.signal.aborted) options.onEnd?.(0);
  });
  return () => controller.abort();
}
