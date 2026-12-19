/**
 * @file terminalApi.test.ts
 * @description The shell protocol without a browser socket: the socket URL (ws or wss, ticket, size), binary output and input, control messages (ready, exit, timeout, error, resize ranges), and how each way of ending is reported once.
 */
import { describe, expect, it, vi } from 'vitest';
import { ShellSession, shellSocketUrl, type ShellEnd, type ShellTicket } from './terminalApi';

class FakeSocket extends EventTarget {
  static readonly OPEN = 1;
  readyState = 1;
  binaryType = '';
  sent: unknown[] = [];
  closed: number | null = null;
  send(data: unknown) {
    this.sent.push(data);
  }
  close(code: number) {
    this.closed = code;
    this.readyState = 3;
  }
  message(data: unknown) {
    this.dispatchEvent(Object.assign(new Event('message'), { data }));
  }
  end() {
    this.dispatchEvent(new Event('close'));
  }
}

vi.stubGlobal('WebSocket', FakeSocket);

function open() {
  const socket = new FakeSocket();
  const output: Uint8Array[] = [];
  const ends: ShellEnd[] = [];
  const ready = vi.fn();
  const session = new ShellSession(socket as unknown as WebSocket, { onReady: ready, onOutput: (b) => output.push(b), onEnd: (e) => ends.push(e) });
  return { socket, session, output, ends, ready };
}

describe('shellSocketUrl', () => {
  const ticket: ShellTicket = { ticket: 'abc', expires: '', container: 'drift-1', socket: '/api/yard/containers/id1/shell/socket' };
  it('uses ws for http and wss for https, with the ticket and size', () => {
    expect(shellSocketUrl(ticket, { cols: 100, rows: 30 }, 'http://yard.local:7080')).toBe('ws://yard.local:7080/api/yard/containers/id1/shell/socket?ticket=abc&cols=100&rows=30');
    expect(shellSocketUrl(ticket, { cols: 80, rows: 24 }, 'https://yard.local')).toMatch(/^wss:\/\/yard\.local\//);
  });
});

describe('ShellSession', () => {
  it('passes output bytes through and sends keystrokes as bytes', () => {
    const { socket, session, output, ready } = open();
    socket.message(JSON.stringify({ type: 'ready', exec: 'e', container: 'c' }));
    expect(ready).toHaveBeenCalled();
    socket.message(new Uint8Array([104, 105]).buffer);
    expect([...(output[0] ?? [])]).toEqual([104, 105]);
    session.write('ls\n');
    expect(ArrayBuffer.isView(socket.sent[0])).toBe(true);
    expect(new TextDecoder().decode(socket.sent[0] as Uint8Array)).toBe('ls\n');
  });

  it('sends resize only inside 1 to 1000', () => {
    const { socket, session } = open();
    session.resize(120, 40);
    session.resize(0, 40);
    session.resize(120, 1001);
    expect(socket.sent.map(String)).toEqual([JSON.stringify({ type: 'resize', cols: 120, rows: 40 })]);
  });

  it('reports the exit code once the socket closes', () => {
    const { socket, ends } = open();
    socket.message(JSON.stringify({ type: 'exit', code: 3 }));
    expect(ends).toEqual([]);
    socket.end();
    socket.end();
    expect(ends).toEqual([{ kind: 'exit', code: 3 }]);
  });

  it('reports timeout, error and a plain close', () => {
    const a = open();
    a.socket.message(JSON.stringify({ type: 'timeout', message: 'idle' }));
    a.socket.end();
    expect(a.ends).toEqual([{ kind: 'timeout', message: 'idle' }]);

    const b = open();
    b.socket.message(JSON.stringify({ type: 'error', message: 'no exec' }));
    b.socket.end();
    expect(b.ends).toEqual([{ kind: 'error', message: 'no exec' }]);

    const c = open();
    c.socket.end();
    expect(c.ends).toEqual([{ kind: 'closed' }]);
  });

  it('stays silent when the caller closes it', () => {
    const { socket, session, ends } = open();
    session.close();
    socket.end();
    expect(socket.closed).toBe(1000);
    expect(ends).toEqual([]);
  });
});
