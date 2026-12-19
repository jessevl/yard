/**
 * @file GoesToPicker.tsx
 * @description "Goes to" in the route editor: choose an app, then one of its ports (the web port marked), or "Type it…" for a container and port, or host:port, that Yard does not list. Choosing an app sets the route's app and target together.
 * Used by: RouteEditor.
 */
import { useState } from 'react';
import { useAppsStore } from '@/stores/appsStore';
import { Field } from './fields';
import { findOption, optionsOf } from './goesTo';

const SELECT = 'h-9 w-full min-w-0 rounded-[var(--radius-tree)] border border-[var(--line-2)] bg-[var(--paper)] px-2.5 text-[13.5px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

function Pill({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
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

interface Props {
  app: string;
  target: string;
  onChange: (next: { app: string; target: string }) => void;
}

export function GoesToPicker({ app, target, onChange }: Props) {
  const apps = useAppsStore((s) => s.list?.apps) ?? [];
  const choosable = apps.filter((a) => optionsOf(a).length > 0);
  const known = target.trim() ? findOption(apps, target) : null;
  // Typed mode: a target Yard does not list, or the person's own choice.
  const [typed, setTyping] = useState(false);
  const typing = typed || (Boolean(target.trim()) && !known && !choosable.some((a) => a.slug === app));
  const current = known?.app ?? choosable.find((a) => a.slug === app);
  const options = current ? optionsOf(current) : [];
  return (
    <div role="group" aria-label="Goes to" className="flex flex-col gap-2">
      <span className="text-[12.5px] font-[550] text-[var(--ink)]">Goes to</span>
      {choosable.length > 0 ? (
        <select
          aria-label="App"
          className={SELECT}
          value={typing ? '' : (current?.slug ?? '')}
          onChange={(event) => {
            const next = choosable.find((a) => a.slug === event.target.value);
            setTyping(false);
            if (!next) return onChange({ app: '', target: '' });
            onChange({ app: next.slug, target: optionsOf(next)[0]?.target ?? '' });
          }}
        >
          <option value="">{typing ? 'Typed below' : 'Choose an app…'}</option>
          {choosable.map((a) => (
            <option key={a.slug} value={a.slug}>
              {a.name}
            </option>
          ))}
        </select>
      ) : null}
      {!typing && current ? (
        <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label={`${current.name} ports`}>
          {options.map((o) => (
            <Pill key={o.target} active={target.trim() === o.target} onClick={() => onChange({ app: current.slug, target: o.target })}>
              {current.name} · {o.port}
              {o.web ? ' (web)' : ''}
            </Pill>
          ))}
          <Pill active={false} onClick={() => setTyping(true)}>
            Type it…
          </Pill>
        </div>
      ) : null}
      {typing || choosable.length === 0 ? (
        <div className="flex flex-col gap-2">
          <Field label="Container and port" placeholder="immich-server:2283" autoCapitalize="none" spellCheck={false} help="A container and its port, or host:port for something on this box." value={target} onChange={(next) => onChange({ app, target: next })} />
          <Field label="App" placeholder="immich" autoCapitalize="none" spellCheck={false} help="Optional. The app this route belongs to." value={app} onChange={(next) => onChange({ app: next, target })} />
        </div>
      ) : null}
    </div>
  );
}
