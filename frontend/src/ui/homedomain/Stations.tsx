/**
 * @file Stations.tsx
 * @description The five stations of a saved home domain as a row (Address, Certificate, Router, Tailscale, Apps: a tile in the state's hue, a word and a short line, joined by a line that fills as stations finish) and the cards under it: blue "Yard is on it", orange "Your turn", one action each (the record to type, which router and where its setting is, the Tailscale admin link, "Move apps now") with "Check again" where a re-check helps. The row stays on the screen afterwards as the health line.
 * Used by: AddressPlate, and the From the internet page (its tile, pill and station row).
 */
import { useState } from 'react';
import type { HomeDomainStatus } from '@/api';
import { AlertTriangle, Check, ExternalLink, Globe, Loader2, LayoutGrid, Lock, Server, Shield, type YardIcon } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ManualRecord } from './ManualRecord';
import { MoveApps } from './MoveApps';
import { ROUTERS, routerHint, type RouterName } from './routerHints';
import { type Station, type StationId, type StationState, type Todo } from './stations';

const ICON: Record<StationId, YardIcon> = { address: Globe, cert: Lock, router: Server, tailscale: Shield, apps: LayoutGrid };
const HUE: Record<StationState, string> = { done: 'green', busy: 'blue', you: 'orange', idle: 'gray' };

export function Tile({ hue, children, size = 40 }: { hue: string; children: React.ReactNode; size?: number }) {
  return (
    <span aria-hidden="true" className="grid flex-shrink-0 place-items-center rounded-[12px]" style={{ width: size, height: size, background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` }}>
      {children}
    </span>
  );
}

const STATE_WORD: Record<StationState, string> = { done: 'Done', busy: 'Yard is on it', you: 'Your turn', idle: 'Not started' };

export function StationRow({ stations, label = 'Setup progress' }: { stations: Station[]; label?: string }) {
  // The line fills as far as the stations are done one after the other.
  const first = stations.findIndex((s) => s.state !== 'done');
  const done = first === -1 ? stations.length : first;
  const n = stations.length;
  return (
    <ol className="relative grid gap-1" style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }} aria-label={label}>
      <span aria-hidden="true" className="absolute top-[19px] h-[3px] rounded-full bg-[var(--line)]" style={{ left: `${50 / n}%`, right: `${50 / n}%` }} />
      <span aria-hidden="true" className="absolute top-[19px] h-[3px] rounded-full" style={{ left: `${50 / n}%`, width: `${Math.max(0, done - 1) * (100 / n)}%`, background: 'var(--hue-green-stroke)' }} />
      {stations.map((s) => {
        const Icon = s.state === 'done' ? Check : s.state === 'busy' ? Loader2 : s.state === 'you' ? AlertTriangle : (s.icon ?? ICON[s.id as StationId]);
        return (
          <li key={s.id} className="relative flex min-w-0 flex-col items-center gap-1 text-center" data-station={s.id} data-state={s.state}>
            <Tile hue={HUE[s.state]}>
              <Icon className={`h-[18px] w-[18px] ${s.state === 'busy' ? 'animate-spin' : ''}`} />
            </Tile>
            <b className="text-[13px] font-[650] text-[var(--ink)]">{s.label}</b>
            <span className="sr-only">{STATE_WORD[s.state]}. </span>
            <small className="break-words text-[11.5px] leading-snug text-[var(--ink-2)] max-sm:sr-only">{s.sub}</small>
          </li>
        );
      })}
    </ol>
  );
}

export function Pill({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={`h-8 rounded-full px-3 text-[13px] font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${active ? 'bg-[var(--coral-soft)] text-[var(--coral-ink)]' : 'border border-[var(--line-2)] bg-[var(--paper)] text-[var(--ink)] hover:bg-[var(--hover)]'}`}
    >
      {children}
    </button>
  );
}

function RouterPicker({ status }: { status: HomeDomainStatus }) {
  const [router, setRouter] = useState<RouterName | null>(null);
  const fallback = status.record.rebindingHint || status.record.nameHint || '';
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Which router?">
        <span className="text-[12.5px] text-[var(--ink-2)]">Which router?</span>
        {ROUTERS.map((r) => (
          <Pill key={r} active={router === r} onClick={() => setRouter(router === r ? null : r)}>
            {r}
          </Pill>
        ))}
      </div>
      {router ? (
        <p role="status" className="text-[12.5px] text-[var(--ink)]">
          {routerHint(router, status.domain, fallback)}
        </p>
      ) : null}
    </div>
  );
}

interface CardProps {
  todo: Todo;
  status: HomeDomainStatus;
  /** Null when the server has no re-check; the button is then hidden. */
  onCheck: (() => Promise<void>) | null;
}

function TodoCard({ todo, status, onCheck }: CardProps) {
  const [checking, setChecking] = useState(false);
  const you = todo.who === 'you';
  const hue = you ? 'orange' : 'blue';
  const Icon = you ? ICON[todo.id] : Loader2;
  const recheck = onCheck && you && todo.id !== 'apps' && !(todo.id === 'tailscale' && status.tailscale.advertised && !status.tailscale.approved);
  return (
    <li className="flex items-start gap-3 rounded-2xl bg-[var(--paper-2)] p-3.5" data-todo={todo.id} data-who={todo.who}>
      <Tile hue={hue} size={36}>
        <Icon className={`h-[18px] w-[18px] ${you ? '' : 'animate-spin'}`} />
      </Tile>
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div>
          <h4 className="text-[14px] font-[650] text-[var(--ink)]">{todo.title}</h4>
          {todo.body ? <p className="mt-0.5 text-[13px] text-[var(--ink-2)]">{todo.body}</p> : null}
        </div>
        {todo.id === 'address' && you && status.record.manual ? <ManualRecord record={status.record.manual} domain={status.domain} /> : null}
        {todo.id === 'router' ? <RouterPicker status={status} /> : null}
        {todo.id === 'tailscale' && you && status.tailscale.advertised && status.tailscale.adminUrl ? (
          <div>
            <a href={status.tailscale.adminUrl} target="_blank" rel="noreferrer" className={OUTLINE_BUTTON}>
              Open Tailscale admin
              <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
            </a>
          </div>
        ) : null}
        {todo.id === 'apps' ? <MoveApps pending={status.appsPending} /> : null}
        {recheck ? (
          <div>
            <button
              type="button"
              disabled={checking}
              onClick={() => {
                setChecking(true);
                void onCheck().finally(() => setChecking(false));
              }}
              className={OUTLINE_BUTTON}
            >
              {checking ? 'Checking…' : 'Check again'}
            </button>
          </div>
        ) : null}
      </div>
    </li>
  );
}

export function TodoCards({ todos, status, onCheck }: { todos: Todo[]; status: HomeDomainStatus; onCheck: (() => Promise<void>) | null }) {
  if (todos.length === 0) return null;
  return (
    <ul className="flex flex-col gap-2" aria-label="What is left">
      {todos.map((t) => (
        <TodoCard key={t.id} todo={t} status={status} onCheck={onCheck} />
      ))}
    </ul>
  );
}
