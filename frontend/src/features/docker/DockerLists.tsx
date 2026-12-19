/**
 * @file DockerLists.tsx
 * @description The four Docker lists: containers, images, volumes and networks as one table each, or as stacked cards on a phone (nothing scrolls sideways at 360 px). Every row opens its side panel (the name is a button, a click elsewhere on the row works too) and has a "…" menu with its actions; actions Docker or Yard would refuse are shown off.
 * Used by: DockerPage.
 */
import { useState, type ReactNode } from 'react';
import type { DockerContainerRow, DockerImageRow, DockerNetworkRow, DockerVolumeRow } from '@/api';
import { formatBytes, formatDateTime } from '@/lib/format';
import { useDockerStore } from '@/stores/dockerStore';
import { engineStatus } from '@/ui/status';
import { StatusChip } from '@/ui/StatusChip';
import { RowMenu, type RowMenuItem } from '@/ui/RowMenu';
import { Cell, NameCell, Row, Table } from '@/ui/Table';
import { AppLinks, Tag } from './dockerParts';
import { imageName, isRunning, plural, portsText, shortId, volumeName } from './dockerText';

/** What a row's menu can ask the page to do. */
export type Ask =
  | { type: 'remove-container'; row: DockerContainerRow }
  | { type: 'remove-image'; row: DockerImageRow }
  | { type: 'remove-volume'; row: DockerVolumeRow }
  | { type: 'remove-network'; row: DockerNetworkRow }
  | { type: 'shell'; row: DockerContainerRow };

interface Item {
  key: string;
  title: string;
  meta: ReactNode;
  mono?: boolean;
  muted?: boolean;
  /** The state, shown beside the name on a phone. */
  status: ReactNode;
  cells: ReactNode[];
  menu: RowMenuItem[];
  menuLabel: string;
  /** What each sort key orders by (the name always; the others where the list has the column). */
  by: Record<string, string | number>;
}

interface Layout {
  /** Per header: the key a click on it sorts by (undefined: not sortable). */
  sorts: readonly (string | undefined)[];
  label: string;
  columns: string;
  headers: string[];
  minWidth: number;
}

const dash = <span className="text-[var(--ink-2)]">—</span>;
const quiet = 'text-[12.5px] text-[var(--ink-2)]';

function containerItems(rows: readonly DockerContainerRow[], ask: (a: Ask) => void, open: (key: string) => void): Item[] {
  return rows.map((c) => {
    const act = (action: 'start' | 'stop' | 'restart') => void useDockerStore.getState().act(c.id, action);
    const menu: RowMenuItem[] = [{ label: 'Open details', onSelect: () => open(c.id) }];
    if (isRunning(c.state)) {
      menu.push({ label: 'Restart', onSelect: () => act('restart'), disabled: c.system }, { label: 'Stop', onSelect: () => act('stop'), disabled: c.system });
    } else menu.push({ label: 'Start', onSelect: () => act('start'), disabled: c.system });
    menu.push({ label: 'Open shell', onSelect: () => ask({ type: 'shell', row: c }), disabled: c.system || c.state !== 'running' });
    menu.push({ label: 'Remove…', danger: true, onSelect: () => ask({ type: 'remove-container', row: c }), disabled: !c.removable });
    return {
      key: c.id,
      title: c.name,
      meta: c.image,
      mono: true,
      status: <StatusChip status={engineStatus(c.state, c.health)} />,
      cells: [
        <StatusChip key="s" status={engineStatus(c.state, c.health)} />,
        <span key="p" className="truncate font-mono text-xs text-[var(--ink-2)]">{portsText(c.ports)}</span>,
        c.system ? <Tag key="a">Yard</Tag> : c.app ? <AppLinks key="a" slugs={[c.app]} /> : dash,
        <span key="c" className={quiet}>{formatDateTime(c.created)}</span>,
      ],
      menu,
      menuLabel: `${c.name} actions`,
      by: { name: c.name, state: c.state, created: c.created },
    };
  });
}

function imageItems(rows: readonly DockerImageRow[], ask: (a: Ask) => void, open: (key: string) => void): Item[] {
  return rows.map((i) => ({
    key: i.id,
    title: imageName(i),
    meta: i.tags.length > 1 ? `also ${i.tags.slice(1).join(', ')}` : shortId(i.id),
    mono: true,
    muted: !i.inUse,
    status: i.dangling ? <Tag>Dangling</Tag> : i.inUse ? <Tag>{plural(i.containers, 'container')}</Tag> : <Tag>Unused</Tag>,
    cells: [
      <span key="z" className="tabular-nums">{formatBytes(i.size)}</span>,
      i.dangling ? <Tag key="u">Dangling</Tag> : i.inUse ? <Tag key="u">{plural(i.containers, 'container')}</Tag> : <Tag key="u">Unused</Tag>,
      <AppLinks key="a" slugs={i.apps} />,
      <span key="c" className={quiet}>{formatDateTime(i.created)}</span>,
    ],
    menu: [
      { label: 'Open details', onSelect: () => open(i.id) },
      { label: 'Remove…', danger: true, onSelect: () => ask({ type: 'remove-image', row: i }), disabled: !i.removable },
    ],
    menuLabel: `${imageName(i)} actions`,
    by: { name: imageName(i), size: i.size, created: i.created },
  }));
}

function volumeItems(rows: readonly DockerVolumeRow[], ask: (a: Ask) => void, open: (key: string) => void): Item[] {
  return rows.map((v) => ({
    key: v.name,
    title: volumeName(v),
    meta: v.mountpoint,
    mono: true,
    muted: !v.inUse,
    status: <Tag>{v.inUse ? 'In use' : 'Unused'}</Tag>,
    cells: [
      <span key="z" className="tabular-nums">{v.size >= 0 ? formatBytes(v.size) : '—'}</span>,
      <span key="u" className={`truncate ${quiet}`}>{v.containers.join(', ') || 'Unused'}</span>,
      <AppLinks key="a" slugs={v.apps} />,
    ],
    menu: [
      { label: 'Open details', onSelect: () => open(v.name) },
      { label: 'Remove…', danger: true, onSelect: () => ask({ type: 'remove-volume', row: v }), disabled: !v.removable },
    ],
    menuLabel: `${volumeName(v)} actions`,
    by: { name: volumeName(v), size: v.size },
  }));
}

function networkItems(rows: readonly DockerNetworkRow[], ask: (a: Ask) => void, open: (key: string) => void): Item[] {
  return rows.map((n) => ({
    key: n.id,
    title: n.name,
    meta: n.builtin ? 'Comes with Docker' : n.internal ? 'Internal, no outside access' : n.scope,
    muted: !n.inUse && !n.builtin,
    status: <Tag>{n.builtin ? 'Built in' : n.inUse ? 'In use' : 'Unused'}</Tag>,
    cells: [
      <span key="d" className="text-[12.5px]">{n.driver}</span>,
      <span key="s" className="truncate font-mono text-xs text-[var(--ink-2)]">{n.subnet ? `${n.subnet}${n.gateway ? ` via ${n.gateway}` : ''}` : '—'}</span>,
      <span key="c" className={`truncate ${quiet}`}>{n.containers.join(', ') || '—'}</span>,
      <AppLinks key="a" slugs={n.apps} />,
    ],
    menu: [
      { label: 'Open details', onSelect: () => open(n.id) },
      { label: 'Remove…', danger: true, onSelect: () => ask({ type: 'remove-network', row: n }), disabled: !n.removable },
    ],
    menuLabel: `${n.name} actions`,
    by: { name: n.name, driver: n.driver },
  }));
}

const LAYOUTS = {
  containers: { sorts: ['name', 'state', undefined, undefined, 'created', undefined], label: 'Containers', columns: 'minmax(0,1.4fr) 130px minmax(0,1fr) minmax(0,0.8fr) 150px 44px', headers: ['Container', 'Status', 'Ports', 'App', 'Created', ''], minWidth: 880 },
  images: { sorts: ['name', 'size', undefined, undefined, 'created', undefined], label: 'Images', columns: 'minmax(0,1.6fr) 90px 120px minmax(0,0.8fr) 150px 44px', headers: ['Image', 'Size', 'Use', 'Apps', 'Created', ''], minWidth: 860 },
  volumes: { sorts: ['name', 'size', undefined, undefined, undefined], label: 'Docker storage', columns: 'minmax(0,1.4fr) 90px minmax(0,1fr) minmax(0,0.8fr) 44px', headers: ['Name', 'Size', 'Used by', 'Apps', ''], minWidth: 800 },
  networks: { sorts: ['name', 'driver', undefined, undefined, undefined, undefined], label: 'Networks', columns: 'minmax(0,1.2fr) 90px minmax(0,1fr) minmax(0,1fr) minmax(0,0.8fr) 44px', headers: ['Network', 'Driver', 'Subnet', 'Containers', 'Apps', ''], minWidth: 860 },
} satisfies Record<string, Layout>;

export type ListKind = keyof typeof LAYOUTS;

interface DockerSort {
  key: string;
  dir: 'asc' | 'desc';
}

/** The phone's Sort menu: the orders the desktop headers give. Numbers and dates start with the most. */
const SORT_LABELS: Record<string, { label: string; first: 'asc' | 'desc' }> = {
  name: { label: 'name', first: 'asc' },
  state: { label: 'status', first: 'asc' },
  size: { label: 'size', first: 'desc' },
  created: { label: 'created', first: 'desc' },
  driver: { label: 'driver', first: 'asc' },
};

function sortItems(items: Item[], sort: DockerSort | null): Item[] {
  if (!sort) return items;
  const sign = sort.dir === 'asc' ? 1 : -1;
  return [...items].sort((a, b) => {
    const x = a.by[sort.key] ?? '';
    const y = b.by[sort.key] ?? '';
    const order = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y), undefined, { sensitivity: 'base', numeric: true });
    return sign * order || String(a.by.name).localeCompare(String(b.by.name));
  });
}

interface ListProps {
  kind: ListKind;
  containers: readonly DockerContainerRow[];
  images: readonly DockerImageRow[];
  volumes: readonly DockerVolumeRow[];
  networks: readonly DockerNetworkRow[];
  /** The key of the row whose panel is open. */
  selected: string | null;
  open: (key: string) => void;
  ask: (a: Ask) => void;
  mobile: boolean;
}

export function DockerList({ kind, containers, images, volumes, networks, selected, open, ask, mobile }: ListProps) {
  const [sort, setSort] = useState<DockerSort | null>(null);
  const layout = LAYOUTS[kind];
  const raw = kind === 'containers' ? containerItems(containers, ask, open) : kind === 'images' ? imageItems(images, ask, open) : kind === 'volumes' ? volumeItems(volumes, ask, open) : networkItems(networks, ask, open);
  const items = sortItems(raw, sort);
  const keys = [...new Set(layout.sorts.filter((k): k is string => k !== undefined))];
  const choices = keys.flatMap((key) => {
    const word = SORT_LABELS[key];
    if (!word) return [];
    const other = word.first === 'asc' ? 'desc' : 'asc';
    const text = (dir: 'asc' | 'desc') => (key === 'name' ? (dir === 'asc' ? 'name A to Z' : 'name Z to A') : key === 'size' ? (dir === 'desc' ? 'largest first' : 'smallest first') : key === 'created' ? (dir === 'desc' ? 'newest first' : 'oldest first') : `${word.label} ${dir === 'asc' ? 'A to Z' : 'Z to A'}`);
    return [{ value: `${key}:${word.first}`, label: `Sort: ${text(word.first)}` }, { value: `${key}:${other}`, label: `Sort: ${text(other)}` }];
  });

  if (mobile) {
    return (
      <>
      <select
        aria-label={`Sort ${layout.label.toLowerCase()}`}
        value={sort ? `${sort.key}:${sort.dir}` : ''}
        onChange={(event) => {
          const [key, dir] = event.target.value.split(':');
          setSort(key ? { key, dir: dir === 'desc' ? 'desc' : 'asc' } : null);
        }}
        className="mb-2 h-8 w-full rounded-full border border-[var(--line-2)] bg-[var(--paper)] px-2.5 text-[13px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
      >
        <option value="">Sort: as Docker lists them</option>
        {choices.map((c) => (
          <option key={c.value} value={c.value}>
            {c.label}
          </option>
        ))}
      </select>
      <ul className="flex flex-col gap-2" aria-label={layout.label}>
        {items.map((item) => (
          <li key={item.key} aria-current={item.key === selected ? true : undefined} className={`flex items-center gap-2 rounded-[var(--radius-list)] border px-3 py-2.5 ${item.key === selected ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)]'} ${item.muted ? 'text-[var(--ink-2)]' : ''}`}>
            <div className="min-w-0 flex-1">
              <button type="button" onClick={() => open(item.key)} className="block max-w-full truncate rounded-sm text-left text-[14px] font-[550] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {item.title}
              </button>
              <span className={`block truncate text-xs text-[var(--ink-2)] ${item.mono ? 'font-mono text-[11.5px]' : ''}`}>{item.meta}</span>
              <span className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">{item.status}</span>
            </div>
            <RowMenu label={item.menuLabel} items={item.menu} />
          </li>
        ))}
      </ul>
      </>
    );
  }

  return (
    <Table
      framed
      label={layout.label}
      columns={layout.columns}
      headers={layout.headers}
      minWidth={layout.minWidth}
      sort={{
        keys: layout.sorts,
        current: sort?.key ?? '',
        dir: sort?.dir ?? 'asc',
        onSort: (key) => setSort((s) => (s?.key === key ? { key, dir: s.dir === 'asc' ? 'desc' : 'asc' } : { key, dir: SORT_LABELS[key]?.first ?? 'asc' })),
      }}
    >
      {items.map((item) => (
        <Row key={item.key} muted={item.muted} selected={item.key === selected} onOpen={() => open(item.key)}>
          <NameCell title={item.title} meta={item.meta} mono={item.mono} onOpen={() => open(item.key)} />
          {item.cells.map((cell, index) => (
            <Cell key={index}>{cell}</Cell>
          ))}
          <Cell>
            <RowMenu label={item.menuLabel} items={item.menu} />
          </Cell>
        </Row>
      ))}
    </Table>
  );
}
