/**
 * @file PortsCard.tsx
 * @description The ports card of the Connection page: one section per purpose (portGroups), each line a port number, what it is for and a small word. "Worth a look" lines say what to do and link to the app; the rest are calm. "Only this box" folds under a count, since it is long and harmless. A line opens its first port in the side panel.
 * Used by: ConnectionPage.
 */
import { AlertTriangle, Lock } from '@/icons/chrome';
import { AppLink } from '@frameer/shell/AppLink';
import { useNetworkStore } from '@/stores/networkStore';
import { StatusChip } from '@/ui/StatusChip';
import { More } from '@/ui/homedomain/More';
import { portKey } from './interfaceKeys';
import { groupPorts, type PortGroup, type PortLine } from './portGroups';
import type { ListeningPort } from '@/api';

function Line({ line, group, open, onOpen }: { line: PortLine; group: PortGroup; open: string | null; onOpen: (key: string) => void }) {
  const routes = useNetworkStore((s) => s.routes);
  const first = line.keys[0];
  const route = line.app ? routes.find((r) => r.app === line.app) : undefined;
  return (
    <li className="grid items-center gap-x-3 gap-y-1 py-2 [grid-template-columns:104px_minmax(0,1fr)_auto] max-sm:[grid-template-columns:72px_minmax(0,1fr)_auto]" data-group={group.id}>
      <button type="button" aria-label={`Open port ${line.ports}`} aria-pressed={first ? open === portKey(first) : false} onClick={() => first && onOpen(portKey(first))} className="justify-self-start rounded-md font-mono text-[13px] font-semibold text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
        {line.ports}
      </button>
      <span className="min-w-0 text-[13.5px]">
        <b className="font-[600] text-[var(--ink)]">{line.title}</b>
        {line.note ? <span className="text-[var(--ink-2)]"> · {line.note}</span> : null}
      </span>
      {group.id === 'look' ? (
        <StatusChip status={{ tone: 'warn', icon: 'alert', label: 'Worth a look' }} />
      ) : group.id === 'self' ? (
        <span className="inline-flex items-center gap-1 text-xs text-[var(--ink-2)]">
          <Lock className="h-3.5 w-3.5" aria-hidden="true" />
          This box
        </span>
      ) : (
        <span className="text-xs text-[var(--ink-2)]">Network</span>
      )}
      {group.id === 'look' ? (
        <p className="col-span-3 flex items-start gap-2 rounded-xl p-2.5 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
          <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
          <span>
            Anyone on your network can open it directly, with no HTTPS{route ? ` and skipping ${route.host}` : ''}. Turn off the published port in the app.{' '}
            {line.app ? (
              <AppLink href={`/apps/${encodeURIComponent(line.app)}`} className="font-medium underline">
                Open {line.app}
              </AppLink>
            ) : null}
          </span>
        </p>
      ) : null}
    </li>
  );
}

export function PortsCard({ ports, open, onOpen }: { ports: readonly ListeningPort[]; open: string | null; onOpen: (key: string) => void }) {
  const groups = groupPorts(ports);
  return (
    <section aria-label="Ports" className="flex flex-col gap-1 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
      <h2 className="text-[16px] font-[650] text-[var(--ink)]">Ports</h2>
      {groups.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">Nothing listens on this box.</p> : null}
      {groups.map((g) =>
        g.id === 'self' ? (
          <More key={g.id} title={`${g.title} (${g.lines.length})`} open={g.lines.some((l) => l.keys.some((k) => portKey(k) === open))}>
            <ul className="divide-y divide-[var(--line)]" aria-label={g.title}>
              {g.lines.map((l) => <Line key={`${l.title}${l.ports}`} line={l} group={g} open={open} onOpen={onOpen} />)}
            </ul>
          </More>
        ) : (
          <div key={g.id} className="flex flex-col">
            <h3 className="mt-2 text-[12.5px] font-medium text-[var(--ink-2)]">{g.title}</h3>
            <ul className="divide-y divide-[var(--line)]" aria-label={g.title}>
              {g.lines.map((l) => <Line key={`${l.title}${l.ports}`} line={l} group={g} open={open} onOpen={onOpen} />)}
            </ul>
          </div>
        ),
      )}
    </section>
  );
}
