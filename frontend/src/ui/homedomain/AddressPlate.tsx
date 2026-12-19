/**
 * @file AddressPlate.tsx
 * @description The saved home domain as one card: the clay house and the name, a chip saying where it stands (getting ready, things to do, or working at home and away), the five stations with "Check again", the cards for what Yard is doing and what is the person's turn, and once the name opens: "This device opens it" and the app addresses. The owner's quiet actions (replace the token, change the name, remove) sit at the foot and in the menu; others see it read only.
 * Used by: AddressesBlock.
 */
import type { HomeDomainStatus } from '@/api';
import { RefreshCw } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { WayPicture } from '@/pictures/network';
import { RowMenu } from '@/ui/RowMenu';
import { StatusChip } from '@/ui/StatusChip';
import { TOOL_BUTTON } from '@/ui/controls';
import { headlineOf, stationsOf, todosOf } from './stations';
import { StationRow, TodoCards } from './Stations';
import { ThisDevice } from './ThisDevice';

const QUIET = 'rounded-md px-2 py-1 text-[13px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

interface Props {
  status: HomeDomainStatus;
  isOwner: boolean;
  onCheck: () => Promise<void>;
  onToken: () => void;
  onName: () => void;
  onRemove: () => void;
}

function AppAddresses({ status }: { status: HomeDomainStatus }) {
  if (status.apps.length === 0) return null;
  return (
    <div>
      <p className="mb-1.5 text-[12.5px] text-[var(--ink-2)]">Open your apps at</p>
      <ul className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(min(100%,230px),1fr))]" aria-label="App addresses">
        {status.apps.map((a) => (
          <li key={a.host} className="flex min-w-0 items-center gap-2.5 rounded-2xl bg-[var(--paper-2)] px-3 py-2.5">
            <span aria-hidden="true" className="grid h-8 w-8 flex-shrink-0 place-items-center rounded-[10px] bg-[var(--paper-3)] text-[13px] font-bold text-[var(--ink)]">
              {(a.host[0] ?? '?').toUpperCase()}
            </span>
            <span className="min-w-0 break-words">
              <a href={`https://${a.host}`} target="_blank" rel="noreferrer" className="font-mono text-[12px] text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {a.host}
              </a>
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

export function AddressPlate({ status, isOwner, onCheck, onToken, onName, onRemove }: Props) {
  const stations = stationsOf(status);
  const todos = todosOf(status, stations);
  const head = headlineOf(status, stations);
  const opens = stations.slice(0, 3).every((s) => s.state === 'done');
  const yardHost = status.apps.find((a) => a.app === 'yard')?.host ?? status.apps[0]?.host ?? '';
  const model = { home: 'on' as const, tailnet: status.tailscale.approved ? ('on' as const) : ('off' as const), public: 'off' as const, cert: null };
  return (
    <section aria-label="Your addresses" className="flex flex-col gap-4 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4">
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2">
        <WayPicture way="home" model={model} />
        <h2 className="min-w-[9rem] flex-1 break-words font-mono text-[22px] font-bold tracking-tight text-[var(--ink)] sm:text-[26px]" data-testid="home-summary">
          {status.domain}
        </h2>
        <StatusChip status={{ tone: head.tone, icon: head.icon, label: head.word }} />
        <button type="button" aria-label="Check again" title="Check again" onClick={() => void onCheck()} className={TOOL_BUTTON}>
          <RefreshCw className="h-4 w-4" aria-hidden="true" />
        </button>
        {isOwner ? (
          <RowMenu
            label="Address actions"
            items={[
              { label: 'Check again', onSelect: () => void onCheck() },
              { label: 'Replace token', onSelect: onToken },
              { label: 'Change name', onSelect: onName },
              { label: 'Remove domain…', danger: true, onSelect: onRemove },
            ]}
          />
        ) : null}
      </div>
      <StationRow stations={stations} />
      {status.error ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {status.error}
        </p>
      ) : null}
      <TodoCards todos={todos} status={status} onCheck={onCheck} />
      {opens && yardHost ? <ThisDevice host={yardHost} /> : null}
      {opens ? <AppAddresses status={status} /> : null}
      <div className="flex flex-wrap items-center gap-1 border-t border-[var(--line)] pt-3">
        {/* Full width on a phone so the links wrap below it instead of squeezing it under them. */}
        <p className="flex w-full min-w-0 items-start gap-1.5 text-[12.5px] text-[var(--ink-2)] sm:w-auto sm:flex-1">
          <LineIcon name="info" size={14} className="mt-0.5 flex-shrink-0" />
          <span className="min-w-0 [overflow-wrap:anywhere]">{status.record.value ? `Tip: reserve ${status.record.value} for this box in your router.` : 'Tip: give this box a fixed address in your router.'}</span>
        </p>
        {isOwner ? (
          <>
            <button type="button" onClick={onToken} className={QUIET}>
              Replace token
            </button>
            <button type="button" onClick={onName} className={QUIET}>
              Change name
            </button>
            <button type="button" onClick={onRemove} className={`${QUIET} !text-[var(--hue-red-ink)]`}>
              Remove
            </button>
          </>
        ) : (
          <span className="text-[13px] text-[var(--ink-2)]">Only the owner can change this.</span>
        )}
      </div>
    </section>
  );
}
