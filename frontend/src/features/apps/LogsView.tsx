/**
 * @file LogsView.tsx
 * @description An app's log (the Logs tab): pick a service or all of them, read the last 200 lines, then follow new ones live over `/logs/stream` from the last line read, so nothing falls in the gap. Pause holds new lines (and counts them) until Resume; Wrap breaks long lines; Copy puts what is shown on the clipboard. Search keeps the lines with every word typed and the level filter shows warnings and errors or errors only; Download saves the last 5000 lines of the chosen service as a text file. A stream that ends (a container restarted) is followed again after a moment.
 * Used by: App detail's Logs tab and the Logs page.
 */
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { followLogs, getAppLogs, requestErrorMessage, type App, type LogLine } from '@/api';
import { Copy, Download, Pause, Play, WrapText } from '@/icons/chrome';
import { filterLines, levelOf, logFileText, type LevelFilter } from './logText';
import { OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import { ErrorLine } from '@/ui/Page';
import { useFillHeight } from '@/lib/useFillHeight';

/** The view keeps the newest lines only, so a chatty app cannot fill the tab's memory. */
const KEEP = 2000;
const RETRY_MS = 3000;

type Phase = 'loading' | 'following' | 'reconnecting';

function clock(time: string): string {
  const date = new Date(time);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function tone(text: string): string {
  const level = levelOf(text);
  return level === 'error' ? 'var(--hue-red-ink)' : level === 'warn' ? 'var(--hue-orange-ink)' : 'var(--ink-2)';
}

const keep = (lines: LogLine[]) => (lines.length > KEEP ? lines.slice(lines.length - KEEP) : lines);

export function LogsView({ app, initialService = '' }: { app: App; initialService?: string }) {
  const services = [...new Set(app.containers.map((c) => c.service || c.name))];
  const many = services.length > 1;
  const [service, setService] = useState(many ? initialService : '');
  const picker = (
    <label className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
      Service
      <select
        value={service}
        onChange={(event) => setService(event.target.value)}
        className="h-8 rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
      >
        {many ? <option value="">All services</option> : null}
        {services.map((name) => (
          <option key={name} value={many ? name : ''}>
            {name}
          </option>
        ))}
      </select>
    </label>
  );
  // A new service starts a new stream with a fresh view.
  return <LogStream key={`${app.slug}|${service}`} app={app} service={service} many={many} picker={picker} />;
}

function LogStream({ app, service, many, picker }: { app: App; service: string; many: boolean; picker: ReactNode }) {
  const [lines, setLines] = useState<LogLine[]>([]);
  const [phase, setPhase] = useState<Phase>('loading');
  const [error, setError] = useState<string | null>(null);
  const [paused, setPaused] = useState(false);
  const [held, setHeld] = useState<LogLine[]>([]);
  const [wrap, setWrap] = useState(false);
  const [copied, setCopied] = useState(false);
  const [query, setQuery] = useState('');
  const [level, setLevel] = useState<LevelFilter>('all');
  const [saving, setSaving] = useState(false);
  const pausedRef = useRef(false);
  const box = useRef<HTMLDivElement>(null);
  const stick = useRef(true);

  useEffect(() => {
    pausedRef.current = paused;
  }, [paused]);

  // Tail, then follow from the last line read; resubscribe after a stream ends.
  useEffect(() => {
    let alive = true;
    let stop: (() => void) | null = null;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let since = '';
    // Lines at the newest instant already shown: the stream starts at that instant, so they may come again.
    let edge = new Set<string>();
    const keyOf = (line: LogLine) => `${line.time}|${line.container}|${line.text}`;
    const onLine = (line: LogLine) => {
      const key = keyOf(line);
      if (edge.has(key)) return;
      if (line.time !== since) edge = new Set();
      edge.add(key);
      since = line.time;
      if (pausedRef.current) setHeld((h) => keep([...h, line]));
      else setLines((l) => keep([...l, line]));
      setPhase('following');
    };
    const follow = () => {
      stop = followLogs(app.slug, {
        service: service || undefined,
        since: since || undefined,
        onLine,
        onEnd: (status) => {
          if (!alive) return;
          if (status === 404) {
            setError('This service is gone from the app.');
            return;
          }
          setPhase('reconnecting');
          retry = setTimeout(() => alive && follow(), RETRY_MS);
        },
      });
    };
    getAppLogs(app.slug, { service: service || undefined, tail: 200 })
      .then((tail) => {
        if (!alive) return;
        setLines(tail);
        since = tail[tail.length - 1]?.time ?? new Date().toISOString();
        edge = new Set(tail.filter((line) => line.time === since).map(keyOf));
        setPhase('following');
        follow();
      })
      .catch((reason: unknown) => {
        if (!alive) return;
        setError(requestErrorMessage(reason, 'Yard could not read this app’s log.'));
        follow();
      });
    return () => {
      alive = false;
      clearTimeout(retry);
      stop?.();
    };
  }, [app.slug, service]);

  // Stay at the bottom while following, unless the person scrolled up to read.
  useLayoutEffect(() => {
    const el = box.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  const resume = () => {
    setPaused(false);
    setLines((l) => keep([...l, ...held]));
    setHeld([]);
  };

  const shown = filterLines(lines, query, level);
  useFillHeight(box, !(shown.length === 0 && phase !== 'loading'));

  const download = () => {
    setSaving(true);
    setError(null);
    getAppLogs(app.slug, { service: service || undefined, tail: 5000 })
      .then((all) => {
        const url = URL.createObjectURL(new Blob([logFileText(all, many && !service)], { type: 'text/plain' }));
        const link = document.createElement('a');
        link.href = url;
        link.download = `${app.slug}${service ? `-${service}` : ''}-logs.txt`;
        link.click();
        URL.revokeObjectURL(url);
      })
      .catch((reason: unknown) => setError(requestErrorMessage(reason, 'Yard could not read the log to save it.')))
      .finally(() => setSaving(false));
  };

  const copy = () => {
    const text = shown.map((line) => `${line.time} ${many ? `${line.service} ` : ''}${line.text}`).join('\n');
    void navigator.clipboard?.writeText(text).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    });
  };

  const status = paused ? `Paused · ${held.length} new ${held.length === 1 ? 'line' : 'lines'} held` : phase === 'loading' ? 'Reading the log…' : phase === 'reconnecting' ? 'The stream ended; following again…' : 'Following live';

  return (
    <div className="flex min-w-0 flex-col gap-3" data-testid="logs-view">
      <div className="flex flex-wrap items-center gap-2">
        {picker}
        <span className="flex-1" />
        <span role="status" className="text-[12.5px] text-[var(--ink-2)]">
          {status}
        </span>
        <button type="button" className={OUTLINE_BUTTON} aria-pressed={paused} onClick={() => (paused ? resume() : setPaused(true))}>
          {paused ? <Play className="h-4 w-4" aria-hidden="true" /> : <Pause className="h-4 w-4" aria-hidden="true" />}
          {paused ? 'Resume' : 'Pause'}
        </button>
        <button type="button" className={`${OUTLINE_BUTTON} aria-pressed:bg-[var(--active)]`} aria-pressed={wrap} onClick={() => setWrap((w) => !w)}>
          <WrapText className="h-4 w-4" aria-hidden="true" />
          Wrap
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={copy} disabled={shown.length === 0}>
          <Copy className="h-4 w-4" aria-hidden="true" />
          {copied ? 'Copied' : 'Copy'}
        </button>
        <button type="button" className={OUTLINE_BUTTON} onClick={download} disabled={saving}>
          <Download className="h-4 w-4" aria-hidden="true" />
          {saving ? 'Saving…' : 'Download'}
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <input
          type="search"
          aria-label="Search the log"
          placeholder="Search the log"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          className="h-8 min-w-0 flex-[1_1_220px] rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
        />
        <Segmented
          label="Level"
          value={level}
          onChange={setLevel}
          options={[
            { value: 'all', label: 'All' },
            { value: 'warn', label: 'Warnings' },
            { value: 'error', label: 'Errors' },
          ]}
        />
        {query || level !== 'all' ? <span className="text-[12.5px] text-[var(--ink-2)]">{shown.length} of {lines.length} lines</span> : null}
      </div>
      <ErrorLine message={error} />
      {shown.length === 0 && phase !== 'loading' ? (
        <EmptyState kind="search" size="compact">
          {lines.length === 0 ? 'Nothing in this log yet. New lines show here as the app writes them.' : 'No line matches the search and level.'}
        </EmptyState>
      ) : (
        <div
          ref={box}
          role="log"
          aria-label={`${app.name} log`}
          aria-live="off"
          tabIndex={0}
          onScroll={(event) => {
            const el = event.currentTarget;
            stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
          }}
          className={`min-h-[240px] overflow-auto [&::-webkit-scrollbar-corner]:bg-transparent rounded-2xl border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-2.5 font-mono text-xs leading-5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${wrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'}`}
        >
          {shown.map((line, index) => (
            <div key={`${line.time}-${index}`} style={{ color: tone(line.text) }}>
              <span className="text-[var(--ink)]">{clock(line.time)}</span>
              {many && !service ? <span className="text-[var(--ink-2)]">{`  ${line.service || line.container}`}</span> : null}
              {`  ${line.text}`}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
