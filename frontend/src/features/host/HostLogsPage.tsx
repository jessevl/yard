/**
 * @file HostLogsPage.tsx
 * @description The server's journal: newest first, filtered by service, this boot and search text (literal, or a pattern; a search covers the last 24 hours unless a wider range is chosen), with older entries on request and a Follow switch that streams new ones. Levels show a word and an icon. The stream is cut every 15 minutes by the server, so the page opens it again; it stops when the filters change.
 * Used by: the /host/logs route.
 */
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { followJournal, getJournal, requestErrorMessage, type JournalEntry, type JournalQuery, type JournalRange, type LogLevel } from '@/api';
import { useHostSystemStore } from '@/stores/hostSystemStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { INPUT_CLASS, SelectField } from '@/ui/fields';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { StatusChip } from '@/ui/StatusChip';
import type { Status } from '@/ui/status';
import { SwitchRow } from './fields';

const LEVEL: Record<LogLevel, Status> = {
  error: { tone: 'bad', icon: 'x', label: 'Error' },
  warning: { tone: 'warn', icon: 'alert', label: 'Warning' },
  notice: { tone: 'info', icon: 'dot', label: 'Notice' },
  info: { tone: 'neutral', icon: 'dot', label: 'Info' },
  debug: { tone: 'neutral', icon: 'dot', label: 'Debug' },
};

const PAGE = 200;
/** Entries kept while following, so a busy journal cannot grow the page without end. */
const KEEP = 1000;

function time(value: string): string {
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? value : d.toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function EntryRow({ entry }: { entry: JournalEntry }) {
  return (
    <li className="flex flex-wrap items-start gap-x-3 gap-y-1 border-t border-[var(--line)] px-3.5 py-2 text-[12.5px] first:border-t-0" data-testid="journal-entry">
      <span className="w-[130px] flex-shrink-0 tabular-nums text-[var(--ink-2)]">{time(entry.time)}</span>
      <span className="w-[84px] flex-shrink-0">
        <StatusChip status={LEVEL[entry.level] ?? LEVEL.info} />
      </span>
      <span className="w-[150px] flex-shrink-0 truncate text-[var(--ink-2)]" title={entry.unit || entry.identifier}>
        {entry.unit || entry.identifier || 'kernel'}
      </span>
      <span className="min-w-0 flex-[1_1_320px] whitespace-pre-wrap break-words font-mono text-xs text-[var(--ink)]">{entry.message}</span>
    </li>
  );
}

export function HostLogsPage() {
  const services = useHostSystemStore((s) => s.services);
  const [unit, setUnit] = useState('');
  const [text, setText] = useState('');
  const [regex, setRegex] = useState(false);
  const [boot, setBoot] = useState(false);
  const [range, setRange] = useState<JournalRange>('24h');
  // The filters that were applied; typing does not search until Search is pressed.
  const [applied, setApplied] = useState<JournalQuery>({});
  const [entries, setEntries] = useState<JournalEntry[] | null>(null);
  const [next, setNext] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [follow, setFollow] = useState(false);
  const [more, setMore] = useState(false);
  const seen = useRef(new Set<string>());

  useEffect(() => {
    if (!useHostSystemStore.getState().services) void useHostSystemStore.getState().loadServices();
  }, []);

  useEffect(() => {
    let live = true;
    getJournal({ ...applied, limit: PAGE }).then(
      (page) => {
        if (!live) return;
        seen.current = new Set(page.entries.map((e) => e.cursor));
        setEntries(page.entries);
        setNext(page.next);
        setError(null);
      },
      (e: unknown) => {
        if (live) setError(requestErrorMessage(e, 'Yard could not read the journal.'));
      },
    );
    return () => {
      live = false;
    };
  }, [applied]);

  useEffect(() => {
    if (!follow) return;
    let stop = () => {};
    let live = true;
    const open = () => {
      stop = followJournal(applied, {
        onEntry: (entry) => {
          if (seen.current.has(entry.cursor)) return;
          seen.current.add(entry.cursor);
          setEntries((list) => [entry, ...(list ?? [])].slice(0, KEEP));
        },
        // The server ends the stream after 15 minutes; a refusal (status > 0) stops following.
        onEnd: (status) => {
          if (!live) return;
          if (status === 0) setTimeout(() => live && open(), 1000);
          else {
            setError('Yard could not follow the journal.');
            setFollow(false);
          }
        },
      });
    };
    open();
    return () => {
      live = false;
      stop();
    };
  }, [follow, applied]);

  const search = useCallback(
    (event: FormEvent) => {
      event.preventDefault();
      const q = text.trim() || undefined;
      setApplied({ unit: unit || undefined, q, regex, boot, range: q ? range : undefined });
    },
    [unit, text, regex, boot, range],
  );

  const older = async () => {
    setMore(true);
    try {
      const page = await getJournal({ ...applied, limit: PAGE, cursor: next });
      for (const e of page.entries) seen.current.add(e.cursor);
      setEntries((list) => [...(list ?? []), ...page.entries]);
      setNext(page.next);
    } catch (e) {
      setError(requestErrorMessage(e, 'Yard could not read older entries.'));
    }
    setMore(false);
  };

  return (
    <Page testId="host-logs-page">
      <PageHeader title="Logs" sub="The server’s journal, newest first." />
      <form onSubmit={search} className="flex flex-wrap items-end gap-3" aria-label="Filter the journal">
        <div className="w-52">
          <SelectField label="Service" value={unit} onChange={(e) => setUnit(e.target.value)}>
            <option value="">Everything</option>
            {(services ?? []).map((s) => (
              <option key={s.unit} value={s.unit}>
                {s.name}
              </option>
            ))}
          </SelectField>
        </div>
        <div className="flex min-w-[220px] flex-[1_1_240px] flex-col gap-1">
          <label htmlFor="journal-search" className="text-[12.5px] font-medium text-[var(--ink-2)]">
            Search
          </label>
          <input id="journal-search" type="search" className={INPUT_CLASS} value={text} onChange={(e) => setText(e.target.value)} maxLength={150} />
        </div>
        <div className="w-44">
          <SelectField label="Search covers" value={range} onChange={(e) => setRange(e.target.value as JournalRange)}>
            <option value="24h">Last 24 hours</option>
            <option value="7d">Last 7 days</option>
            <option value="30d">Last 30 days</option>
            <option value="all">All time (slow)</option>
          </SelectField>
        </div>
        <label className="flex h-9 items-center gap-2 text-[13px]">
          <input type="checkbox" checked={regex} onChange={(e) => setRegex(e.target.checked)} />
          Pattern
        </label>
        <label className="flex h-9 items-center gap-2 text-[13px]">
          <input type="checkbox" checked={boot} onChange={(e) => setBoot(e.target.checked)} />
          This boot only
        </label>
        <button type="submit" className={OUTLINE_BUTTON}>
          Search
        </button>
        <div className="ml-auto">
          <SwitchRow label="Follow" checked={follow} onChange={setFollow} />
        </div>
      </form>
      <ErrorLine message={error} />
      {entries === null ? (
        error ? null : <p className="text-[13px] text-[var(--ink-2)]">Reading the journal…</p>
      ) : entries.length === 0 ? (
        <p className="text-[13.5px] text-[var(--ink-2)]">{applied.q && applied.range && applied.range !== 'all' ? 'Nothing in that time matches. Widen “Search covers” to look further back.' : 'Nothing in the journal matches.'}</p>
      ) : (
        <ul aria-label="Journal entries" className="overflow-hidden rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)]">
          {entries.map((entry) => (
            <EntryRow key={entry.cursor} entry={entry} />
          ))}
        </ul>
      )}
      {next && entries && entries.length > 0 ? (
        <button type="button" className={`${OUTLINE_BUTTON} self-start`} disabled={more} onClick={() => void older()}>
          {more ? 'Reading…' : 'Older entries'}
        </button>
      ) : null}
    </Page>
  );
}
