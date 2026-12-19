/**
 * @file AppsViews.tsx
 * @description The three ways the Apps list is drawn: the list (icon, name over a meta line with the containers and where it answers, state as a dot and a word, CPU, memory, the app's data and files as two small sizes, the version with a blue "Update" pill above it when one is ready, and the "…" menu), the tiles view (the same facts as a card) and the phone column. Stopped apps are dimmed. A click on a row or tile anywhere but its buttons opens the app; the name is the real link for the keyboard.
 * Used by: AppsPage.
 */
import { useRef, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react';
import { useRouter } from '@tanstack/react-router';
import type { App, StorageMap } from '@/api';
import { ArrowUp } from '@/icons/chrome';
import { formatBytes, formatPercent } from '@/lib/format';
import { useUpdatesStore } from '@/stores/updatesStore';
import { AppLink } from '@frameer/shell/AppLink';
import { AppIcon } from '@/ui/controls';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { kindClass } from '@/ui/space/kinds';
import { AppStatusWord } from './AppStatusWord';
import { appSpaceOf } from './appSpace';
import { OpenAt } from './appParts';
import { appMeta } from './appText';
import { nextSort, type Sort, type SortKey } from './appSort';
import type { AppSelection } from './useAppSelection';
import { openTarget } from './updates/routeText';
import { UpdateBadge } from './updates/UpdateBadge';

const NAME_LINK = 'rounded-sm text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

/** Draws an app's "…" menu; the page owns the dialogs the menu opens. */
export type MenuFor = (app: App) => ReactNode;

interface ViewProps {
  apps: readonly App[];
  menu: MenuFor;
  /** The storage map, for the Storage column; null until it is read. */
  map: StorageMap | null;
}

/** A part of the meta line after a dot, spaced the same as every other part. */
function Dot({ children }: { children: ReactNode }) {
  return (
    <>
      <span aria-hidden="true">·</span>
      <span className="flex-shrink-0">{children}</span>
    </>
  );
}

/** "4 containers · GPU · docs.orchard.home": what the app is made of and where it answers. An app deploying or updating says what it is doing instead. */
function MetaLine({ app }: { app: App }) {
  const routes = useUpdatesStore((s) => s.routes?.[app.slug]);
  const names = useUpdatesStore((s) => s.names);
  if (['deploying', 'updating', 'removing'].includes(app.state)) return <>{appMeta(app)}</>;
  const n = app.containers.length;
  const answers = openTarget(app, routes, names) !== null;
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-1.5">
      <span className="flex-shrink-0">
        {n} {n === 1 ? 'container' : 'containers'}
      </span>
      {app.gpu ? <Dot>GPU</Dot> : null}
      {answers ? (
        <>
          <span aria-hidden="true">·</span>
          <OpenAt app={app} />
        </>
      ) : app.hostNetwork ? (
        <Dot>host network</Dot>
      ) : null}
    </span>
  );
}

/** A kind square and a size: "310 MB". */
function Size({ kind, bytes, label }: { kind: 'appData' | 'files'; bytes: number; label: string }) {
  return (
    <span className={`inline-flex items-center gap-1.5 ${kindClass(kind)}`} title={`${label} ${formatBytes(bytes)}`}>
      <span className="sp-sq" aria-hidden="true" />
      <b className="font-[550] tabular-nums text-[var(--ink)]">{formatBytes(bytes)}</b>
      <span className="sr-only">{label}</span>
    </span>
  );
}

/** The app's data and files from the storage map; a dash when nothing is measured. */
export function StorageCell({ map, app }: { map: StorageMap | null; app: App }) {
  const space = appSpaceOf(map, app);
  if (space.appData === null && space.files === null) return <span className="text-[var(--ink-2)]">—</span>;
  return (
    <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[12px]">
      {space.appData !== null ? <Size kind="appData" bytes={space.appData} label="App data" /> : null}
      {space.files !== null ? <Size kind="files" bytes={space.files} label="Files" /> : null}
    </span>
  );
}

function Version({ app }: { app: App }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <span className="min-w-0 truncate font-mono text-[12px] text-[var(--ink-2)]">{app.version || '—'}</span>
      {app.updateAvailable ? <UpdateBadge /> : null}
    </span>
  );
}

const SORT_COLUMNS: readonly (SortKey | undefined)[] = [undefined, 'name', 'state', 'cpu', 'memory', undefined, 'updates', undefined];

/** The list: a box per row (shift-click for a range), sortable name, state, CPU, memory and update columns, and the "…" menu. */
export function AppsTable({ apps, menu, map, sort, onSort, selection }: ViewProps & { sort: Sort; onSort: (sort: Sort) => void; selection: AppSelection }) {
  const router = useRouter();
  const order = apps.map((a) => a.slug);
  const all = apps.length > 0 && apps.every((a) => selection.selected.has(a.slug));
  return (
    <Table
      framed
      label="Apps"
      columns="28px minmax(0,1.5fr) 118px 62px 78px minmax(0,1.1fr) 140px 40px"
      headers={['', 'App', 'Status', 'CPU', 'Memory', 'Storage', 'Version', '']}
      align={[undefined, undefined, undefined, 'right', 'right']}
      minWidth={940}
      testId="apps-table"
      sort={{ keys: SORT_COLUMNS, current: sort.key, dir: sort.dir, onSort: (key) => onSort(nextSort(sort, key as SortKey)) }}
      headerCells={{
        0: <input type="checkbox" aria-label="Select all apps in view" checked={all} onChange={() => selection.setAll(order, !all)} className="h-4 w-4 accent-[var(--coral-strong)]" />,
        7: <span className="sr-only">Actions</span>,
      }}
    >
      {apps.map((app) => {
        const stopped = app.state === 'stopped';
        return (
          <Row key={app.slug} testId={`app-row-${app.slug}`} muted={stopped} selected={selection.selected.has(app.slug)} onOpen={() => router.history.push(`/apps/${app.slug}`)}>
            <Cell>
              <input
                type="checkbox"
                aria-label={`Select ${app.name}`}
                checked={selection.selected.has(app.slug)}
                onChange={() => undefined}
                onClick={(event) => selection.toggle(app.slug, order, event.shiftKey)}
                className="h-4 w-4 accent-[var(--coral-strong)]"
              />
            </Cell>
            <NameCell
              icon={<AppIcon initials={app.icon.initials} hue={app.icon.hue} size="list" muted={stopped} app={app} />}
              title={
                <AppLink href={`/apps/${app.slug}`} className={`${NAME_LINK} truncate font-semibold ${stopped ? 'text-[var(--ink-2)]' : ''}`}>
                  {app.name}
                </AppLink>
              }
              meta={<MetaLine app={app} />}
            />
            <Cell>
              <AppStatusWord app={app} />
            </Cell>
            <Cell align="right" className="tabular-nums text-[var(--ink-2)]">{app.usage ? formatPercent(app.usage.cpuPercent) : '—'}</Cell>
            <Cell align="right" className="tabular-nums text-[var(--ink-2)]">{app.usage ? formatBytes(app.usage.memBytes) : '—'}</Cell>
            <Cell>
              <StorageCell map={map} app={app} />
            </Cell>
            <Cell>
              <Version app={app} />
            </Cell>
            <Cell>{menu(app)}</Cell>
          </Row>
        );
      })}
    </Table>
  );
}

/** The tiles view, one card per app. */
export function AppsTiles({ apps, menu, map }: ViewProps) {
  const router = useRouter();
  return (
    <ul aria-label="Apps" className="grid gap-3 [grid-template-columns:repeat(auto-fill,minmax(270px,1fr))]" data-testid="apps-tiles">
      {apps.map((app) => {
        const stopped = app.state === 'stopped';
        return (
          <li
            key={app.slug}
            data-testid={`app-tile-${app.slug}`}
            onClick={(event) => {
              if (event.target instanceof Element && event.target.closest('button, a')) return;
              router.history.push(`/apps/${app.slug}`);
            }}
            className={`flex cursor-pointer flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4 hover:bg-[var(--hover)] ${stopped ? 'text-[var(--ink-2)]' : ''}`}
          >
            <div className="flex items-start gap-3">
              <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="list" muted={stopped} app={app} />
              <span className="min-w-0 flex-1">
                <AppLink href={`/apps/${app.slug}`} className={`${NAME_LINK} block truncate text-[14px] font-semibold ${stopped ? 'text-[var(--ink-2)]' : ''}`}>
                  {app.name}
                </AppLink>
                <span className="block truncate text-xs text-[var(--ink-2)]">
                  <MetaLine app={app} />
                </span>
              </span>
              {menu(app)}
            </div>
            <div className="flex items-center gap-2">
              <AppStatusWord app={app} />
              <span className="flex-1" />
              <span className="text-xs tabular-nums text-[var(--ink-2)]">{app.usage ? `${formatPercent(app.usage.cpuPercent)} · ${formatBytes(app.usage.memBytes)}` : '—'}</span>
            </div>
            <div className="flex min-h-5 items-end justify-between gap-2 border-t border-[var(--line)] pt-2.5">
              <StorageCell map={map} app={app} />
              <Version app={app} />
            </div>
          </li>
        );
      })}
    </ul>
  );
}

/** How long a finger rests on a row before it becomes a selection (the usual long-press). */
const HOLD_MS = 450;

/**
 * Apps as a single column on a phone; the "…" menu sits beside the link, with the state and usage under the name. A long press chooses an
 * app and from then on a tap adds or removes one, until Cancel or Esc leaves the selection; the bulk bar is a bar over the tab bar.
 */
export function AppsColumn({ apps, menu, selection }: { apps: readonly App[]; menu: MenuFor; selection: AppSelection }) {
  const order = apps.map((a) => a.slug);
  const selecting = selection.selected.size > 0;
  const hold = useRef<{ timer: number; x: number; y: number; fired: boolean } | null>(null);
  const stop = () => {
    if (hold.current) window.clearTimeout(hold.current.timer);
  };
  const press = (slug: string) => (event: ReactPointerEvent) => {
    stop();
    const state = { timer: 0, x: event.clientX, y: event.clientY, fired: false };
    state.timer = window.setTimeout(() => {
      state.fired = true;
      selection.toggle(slug, order, false);
      navigator.vibrate?.(12);
    }, HOLD_MS);
    hold.current = state;
  };
  const move = (event: ReactPointerEvent) => {
    if (hold.current && Math.hypot(event.clientX - hold.current.x, event.clientY - hold.current.y) > 10) stop();
  };
  const tap = (slug: string) => (event: ReactMouseEvent) => {
    const fired = hold.current?.fired ?? false;
    hold.current = null;
    if (fired) event.preventDefault();
    else if (selecting) {
      event.preventDefault();
      selection.toggle(slug, order, false);
    }
  };
  return (
    <>
      <ul aria-label="Apps" className={`flex flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-1 ${selecting ? 'mb-28' : ''}`}>
        {apps.map((app, index) => {
          const picked = selection.selected.has(app.slug);
          return (
            <li key={app.slug} data-testid={`app-item-${app.slug}`} aria-selected={selecting ? picked : undefined} className={`flex items-center gap-1 ${index ? 'border-t border-[var(--line)]' : ''} ${picked ? 'bg-[var(--coral-soft)]' : ''}`}>
              {selecting ? (
                <input type="checkbox" aria-label={`Select ${app.name}`} checked={picked} onChange={() => selection.toggle(app.slug, order, false)} className="h-5 w-5 flex-shrink-0 accent-[var(--coral-strong)]" />
              ) : null}
              <AppLink
                href={`/apps/${app.slug}`}
                onPointerDown={press(app.slug)}
                onPointerMove={move}
                onPointerUp={stop}
                onPointerCancel={stop}
                onContextMenu={(event: ReactMouseEvent) => event.preventDefault()}
                onClick={tap(app.slug)}
                className="flex min-h-14 min-w-0 flex-1 select-none items-center gap-3 py-2 [-webkit-touch-callout:none] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
              >
                <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" muted={app.state === 'stopped'} app={app} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[14px] font-semibold text-[var(--ink)]">{app.name}</span>
                  <span className="flex items-center gap-x-1.5 whitespace-nowrap text-xs tabular-nums text-[var(--ink-2)]">
                    {app.updateAvailable ? (
                      <span className="inline-flex flex-shrink-0 items-center gap-0.5 font-[550]" style={{ color: 'var(--hue-blue-ink)' }} data-testid="update-badge" title="A newer image is available">
                        <ArrowUp className="h-3 w-3" strokeWidth={2.4} aria-hidden="true" />
                        Update
                      </span>
                    ) : null}
                    <span className="min-w-0 truncate">{app.usage ? `${formatPercent(app.usage.cpuPercent)} CPU · ${formatBytes(app.usage.memBytes)}` : appMeta(app)}</span>
                  </span>
                </span>
                <AppStatusWord app={app} />
              </AppLink>
              {menu(app)}
            </li>
          );
        })}
      </ul>
      {!selecting && apps.length > 1 ? <p className="px-1 text-center text-xs text-[var(--ink-2)]">Press and hold an app to choose several.</p> : null}
    </>
  );
}
