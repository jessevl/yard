/**
 * @file logStream.test.ts
 * @description Parsing the log stream's server-sent events: events split across chunks, CRLF, comments (": ping"), multi-line data, and log lines that are not JSON.
 */
import { describe, expect, it } from 'vitest';
import { parseLogEvent, SseParser, type SseEvent } from './logStream';

const line = { time: '2026-10-22T13:57:39.112Z', stream: 'stdout', text: 'GET /api/server/ping 200', container: 'immich-immich-server-1', service: 'immich-server' };

describe('SseParser', () => {
  it('reads events and skips comments', () => {
    const parser = new SseParser();
    const events = parser.push(`: following\n\nevent: log\ndata: ${JSON.stringify(line)}\n\n: ping\n\n`);
    expect(events).toEqual([{ event: 'log', data: JSON.stringify(line) }]);
  });

  it('joins events split anywhere across chunks, with CRLF', () => {
    const parser = new SseParser();
    const text = `event: log\r\ndata: ${JSON.stringify(line)}\r\n\r\nevent: log\r\ndata: {"time":"t","text":"second"}\r\n\r\n`;
    const out: SseEvent[] = [];
    for (let i = 0; i < text.length; i += 7) out.push(...parser.push(text.slice(i, i + 7)));
    expect(out.map((event) => event.data)).toEqual([JSON.stringify(line), '{"time":"t","text":"second"}']);
  });

  it('joins multi-line data and defaults the event name', () => {
    const parser = new SseParser();
    expect(parser.push('data: one\ndata: two\n\n')).toEqual([{ event: 'message', data: 'one\ntwo' }]);
  });
});

describe('parseLogEvent', () => {
  it('reads log lines and ignores everything else', () => {
    expect(parseLogEvent({ event: 'log', data: JSON.stringify(line) })).toEqual(line);
    expect(parseLogEvent({ event: 'log', data: JSON.stringify({ ...line, stream: 'weird' }) })?.stream).toBe('stdout');
    expect(parseLogEvent({ event: 'message', data: JSON.stringify(line) })).toBeNull();
    expect(parseLogEvent({ event: 'log', data: 'not json' })).toBeNull();
    expect(parseLogEvent({ event: 'log', data: '{"text":1}' })).toBeNull();
  });
});
