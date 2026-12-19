/**
 * @file terminalApi.ts
 * @description The shell in a container (contract: docs/api/terminal.md). A browser cannot send the token on a WebSocket, so a shell opens in two steps: a one-time ticket over normal auth, then the socket with the ticket in the query. `ShellSession` speaks the socket's protocol (binary frames for the terminal's bytes, JSON text frames for control messages) and knows nothing about xterm, so it is tested on its own.
 * Used by: the terminal view, through `@/api`.
 */
import { pb } from './client';

export interface ShellTicket {
  ticket: string;
  expires: string;
  container: string;
  socket: string;
}

export async function openShellTicket(containerId: string): Promise<ShellTicket> {
  return pb.send<ShellTicket>(`/api/yard/containers/${encodeURIComponent(containerId)}/shell`, { method: 'POST' });
}

/** The host shell: a login shell of the signed-in admin's own Linux account, never root. */
export async function openHostShellTicket(): Promise<ShellTicket> {
  return pb.send<ShellTicket>('/api/yard/host/shell', { method: 'POST' });
}

/** The socket's URL: the page's origin with ws or wss, the ticket and the starting size. */
export function shellSocketUrl(ticket: ShellTicket, size: { cols: number; rows: number }, origin: string = window.location.origin): string {
  const url = new URL(ticket.socket, origin);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  url.searchParams.set('ticket', ticket.ticket);
  url.searchParams.set('cols', String(size.cols));
  url.searchParams.set('rows', String(size.rows));
  return url.toString();
}

/** How a session ended. `exit` carries the shell's code. */
export type ShellEnd = { kind: 'exit'; code: number } | { kind: 'timeout'; message: string } | { kind: 'error'; message: string } | { kind: 'closed' };

interface ShellHandlers {
  onReady: () => void;
  onOutput: (bytes: Uint8Array) => void;
  onEnd: (end: ShellEnd) => void;
}

/** Pings keep proxies from closing a quiet socket. */
const PING_MS = 25_000;

interface ControlMessage {
  type: string;
  code?: number;
  message?: string;
}

export class ShellSession {
  private ended = false;
  private pending: ShellEnd | null = null;
  private ping: ReturnType<typeof setInterval> | undefined;
  private readonly encoder = new TextEncoder();

  constructor(
    private readonly socket: WebSocket,
    private readonly handlers: ShellHandlers,
  ) {
    socket.binaryType = 'arraybuffer';
    socket.addEventListener('open', () => {
      this.ping = setInterval(() => this.control({ type: 'ping' }), PING_MS);
    });
    socket.addEventListener('message', (event) => this.receive(event.data as unknown));
    socket.addEventListener('close', () => this.finish(this.pending ?? { kind: 'closed' }));
    socket.addEventListener('error', () => this.finish(this.pending ?? { kind: 'error', message: 'The connection to the container failed.' }));
  }

  private receive(data: unknown): void {
    if (data instanceof ArrayBuffer) {
      this.handlers.onOutput(new Uint8Array(data));
      return;
    }
    if (typeof data !== 'string') return;
    let message: ControlMessage;
    try {
      message = JSON.parse(data) as ControlMessage;
    } catch {
      return;
    }
    if (message.type === 'ready') this.handlers.onReady();
    else if (message.type === 'exit') this.pending = { kind: 'exit', code: message.code ?? -1 };
    else if (message.type === 'timeout') this.pending = { kind: 'timeout', message: message.message ?? 'The shell was closed after being idle.' };
    else if (message.type === 'error') this.pending = { kind: 'error', message: message.message ?? 'The shell could not be opened.' };
  }

  private control(message: Record<string, unknown>): void {
    if (this.socket.readyState === WebSocket.OPEN) this.socket.send(JSON.stringify(message));
  }

  private finish(end: ShellEnd): void {
    if (this.ended) return;
    this.ended = true;
    clearInterval(this.ping);
    this.handlers.onEnd(end);
  }

  /** Keystrokes and pasted text, as the raw bytes the process reads. */
  write(text: string): void {
    if (this.socket.readyState === WebSocket.OPEN) this.socket.send(this.encoder.encode(text));
  }

  resize(cols: number, rows: number): void {
    if (cols < 1 || rows < 1 || cols > 1000 || rows > 1000) return;
    this.control({ type: 'resize', cols, rows });
  }

  /** Closes the socket for good; no end is reported for a close the caller asked for. */
  close(): void {
    this.ended = true;
    clearInterval(this.ping);
    this.socket.close(1000);
  }
}
