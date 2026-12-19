/**
 * @file Terminal.tsx
 * @description A shell in a container or on the host drawn with xterm.js. It asks for a one-time ticket, opens the WebSocket with it and carries keystrokes and output as bytes; the terminal's size follows its box (fit addon) and is sent as `resize`. It says how the session ended (the shell exited with a code, the idle time ran out, the connection failed) and offers a new session. xterm's screen-reader mode is on, the input has a name, and Shift+Escape moves focus out because Tab and Escape belong to the shell.
 * Loaded on demand (see LazyTerminal) so xterm stays out of the main bundle. Colours are read from Frameer's tokens when the terminal opens.
 * Used by: the container ShellDialog and the Host terminal page (loaded lazily by both).
 */
import { FitAddon } from '@xterm/addon-fit';
import { Terminal as Xterm } from '@xterm/xterm';
import '@xterm/xterm/css/xterm.css';
import { useCallback, useEffect, useRef, useState } from 'react';
import { requestErrorMessage, ShellSession, shellSocketUrl, type ShellTicket } from '@/api';
import { Loader2 } from '@/icons/chrome';
import { CORAL_BUTTON } from '@/ui/controls';
import { endText } from './endText';

type Phase = { kind: 'connecting' } | { kind: 'live' } | { kind: 'ended'; text: string };

function token(name: string, fallback: string): string {
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return value || fallback;
}

interface TerminalProps {
  /** Names the target; a different one is a new session. */
  target: string;
  /** Asks for the one-time ticket of this target. */
  open: () => Promise<ShellTicket>;
  label: string;
  /** What a refused start says when the server gave no words. */
  failText?: string;
}

export function Terminal({ target, open, label, failText = 'Yard could not open a shell.' }: TerminalProps) {
  const openRef = useRef(open);
  const failRef = useRef(failText);
  useEffect(() => {
    openRef.current = open;
    failRef.current = failText;
  });
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<Xterm | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const session = useRef<ShellSession | null>(null);
  const [phase, setPhase] = useState<Phase>({ kind: 'connecting' });
  const [attempt, setAttempt] = useState(0);

  // One xterm for as long as the view is open.
  useEffect(() => {
    if (!host.current) return;
    const terminal = new Xterm({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: token('--font-mono', 'ui-monospace, monospace'),
      screenReaderMode: true,
      theme: { background: token('--paper', '#ffffff'), foreground: token('--ink', '#111111'), cursor: token('--ink', '#111111'), selectionBackground: token('--active', '#cccccc') },
    });
    const fitter = new FitAddon();
    terminal.loadAddon(fitter);
    terminal.open(host.current);
    terminal.textarea?.setAttribute('aria-label', label);
    // Tab and Escape go to the shell; Shift+Escape is the way out for keyboard users.
    terminal.attachCustomKeyEventHandler((event) => {
      if (event.type === 'keydown' && event.key === 'Escape' && event.shiftKey) {
        document.getElementById('shell-leave')?.focus();
        return false;
      }
      return true;
    });
    const data = terminal.onData((text) => session.current?.write(text));
    const resized = terminal.onResize(({ cols, rows }) => session.current?.resize(cols, rows));
    const refit = () => {
      try {
        fitter.fit();
      } catch {
        // The box has no size yet (closed or hidden): the next resize fits it.
      }
    };
    refit();
    const observer = new ResizeObserver(refit);
    observer.observe(host.current);
    term.current = terminal;
    fit.current = fitter;
    return () => {
      observer.disconnect();
      data.dispose();
      resized.dispose();
      session.current?.close();
      session.current = null;
      terminal.dispose();
      term.current = null;
      fit.current = null;
    };
  }, [label]);

  // One session per attempt.
  useEffect(() => {
    const terminal = term.current;
    if (!terminal) return;
    let live = true;
    let opened: ShellSession | null = null;
    openRef.current()
      .then((ticket) => {
        if (!live) return;
        const socket = new WebSocket(shellSocketUrl(ticket, { cols: terminal.cols, rows: terminal.rows }));
        opened = new ShellSession(socket, {
          onReady: () => {
            setPhase({ kind: 'live' });
            terminal.focus();
          },
          onOutput: (bytes) => terminal.write(bytes),
          onEnd: (end) => {
            if (live) setPhase({ kind: 'ended', text: endText(end) });
          },
        });
        session.current = opened;
      })
      .catch((error: unknown) => {
        if (live) setPhase({ kind: 'ended', text: requestErrorMessage(error, failRef.current) });
      });
    return () => {
      live = false;
      opened?.close();
      if (session.current === opened) session.current = null;
    };
  }, [target, attempt]);

  const again = useCallback(() => {
    term.current?.reset();
    setPhase({ kind: 'connecting' });
    setAttempt((n) => n + 1);
  }, []);

  return (
    <div className="flex flex-col gap-2" data-testid="terminal">
      <div ref={host} role="group" aria-label={`Terminal, ${label}`} className="h-[420px] overflow-hidden rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-2" />
      <div className="flex min-h-8 flex-wrap items-center gap-2 text-[13px]" role="status" aria-live="polite">
        {phase.kind === 'connecting' ? (
          <span className="inline-flex items-center gap-2 text-[var(--ink-2)]">
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            Opening a shell…
          </span>
        ) : null}
        {phase.kind === 'live' ? <span className="text-[var(--ink-2)]">Connected. Shift+Escape leaves the terminal; Tab and Escape go to the shell.</span> : null}
        {phase.kind === 'ended' ? (
          <>
            <span className="text-[var(--ink)]">{phase.text}</span>
            <button type="button" className={CORAL_BUTTON} onClick={again}>
              New session
            </button>
          </>
        ) : null}
      </div>
    </div>
  );
}
