/**
 * @file FolderPicker.tsx
 * @description The disk-aware folder picker of a Settings folder row: a button that names the folder (glyph, name, the disk it is on, its path on the server), and a popover listbox under it. The popover has a search field that also takes a typed path on the server or a Docker store's name (today's free text still works), then the folders grouped by disk with the disk's jar, its uses and its space; "New folder on <disk>…" makes a folder there with the existing folder creation; the backup disk is listed but off ("Only for Yard's backups"). Arrow keys move through the options, Enter picks, Escape closes and returns to the button.
 * Used by: the Folders editor of a service's settings.
 */
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { createFolder, requestErrorMessage } from '@/api';
import { ChevronRight, Database, Folder, Plus, Search, Share2 } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useStorageMap } from '@/lib/useStorageMap';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { DiskChip, DiskSpacePill, MapDiskJar } from '@/ui/moves/diskParts';
import { KindTag } from '@/ui/space/KindTag';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { filterGroups, folderPath, groupsOf, currentOf, typedChoice, type PickGroup, type PickOption } from '@/ui/folderpick/pickerModel';

type Item =
  | { id: string; type: 'option'; option: PickOption }
  | { id: string; type: 'new'; group: PickGroup }
  | { id: string; type: 'typed'; source: string; kind: 'bind' | 'volume' };

interface Props {
  /** What the row points at now: a path on the server or a Docker store's name; empty for a new row. */
  source: string;
  kind: 'bind' | 'volume';
  app: { slug: string; name: string };
  /** The accessible name of the button, e.g. "web folder 2". */
  label: string;
  onPick: (source: string, kind: 'bind' | 'volume') => void;
}

const optionIcon = (o: PickOption) => (o.shared ? Share2 : o.kind === 'appData' ? Database : Folder);

export function FolderPicker({ source, kind, app, label, onPick }: Props) {
  const { map } = useStorageMap();
  const disks = useDisksStore((s) => s.list?.disks);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const [making, setMaking] = useState<PickGroup | null>(null);
  const [name, setName] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const listId = useId();
  useEffect(() => {
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, []);

  const all = useMemo(() => groupsOf(map, app), [map, app]);
  const groups = filterGroups(all, query);
  const typed = typedChoice(query, all);
  const current = currentOf(source, kind, all, map);
  const items: Item[] = [
    ...groups.flatMap((g) => [
      ...g.options.map((option) => ({ id: `${listId}-o-${option.value}`, type: 'option' as const, option })),
      ...(g.canCreate && !query.trim() && diskId(g, disks) ? [{ id: `${listId}-n-${g.disk.serial}`, type: 'new' as const, group: g }] : []),
    ]),
    // Last, so Enter picks a folder the search found; with nothing found it is the only item.
    ...(typed ? [{ id: `${listId}-typed`, type: 'typed' as const, ...typed }] : []),
  ];
  const typedItem = items.find((i) => i.type === 'typed');
  const at = Math.min(active, Math.max(0, items.length - 1));

  const close = (focus: boolean) => {
    setOpen(false);
    setMaking(null);
    setQuery('');
    setProblem(null);
    if (focus) button.current?.focus();
  };
  const choose = (item: Item | undefined) => {
    if (!item) return;
    if (item.type === 'new') {
      setMaking(item.group);
      setName('');
      return;
    }
    if (item.type === 'typed') onPick(item.source, item.kind);
    else onPick(item.option.value, 'bind');
    close(true);
  };

  const create = async () => {
    const id = making ? diskId(making, disks) : '';
    const path = folderPath(name);
    if (!id || !path) return;
    setBusy(true);
    setProblem(null);
    try {
      const folder = await createFolder({ name: name.trim(), disk: id, path });
      void useStorageMapStore.getState().load();
      onPick(folder.abs, 'bind');
      close(true);
    } catch (reason) {
      setProblem(requestErrorMessage(reason, 'Yard could not make the folder.'));
    } finally {
      setBusy(false);
    }
  };

  const onKey = (event: React.KeyboardEvent) => {
    if (event.key === 'Escape') {
      event.stopPropagation();
      close(true);
    } else if (making) return;
    else if (event.key === 'ArrowDown') {
      event.preventDefault();
      setActive(Math.min(items.length - 1, at + 1));
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      setActive(Math.max(0, at - 1));
    } else if (event.key === 'Enter') {
      event.preventDefault();
      choose(items[at]);
    }
  };

  const CurrentIcon = current?.kind === 'appData' ? Database : Folder;
  return (
    <div ref={root} className="relative min-w-0" onKeyDown={open ? onKey : undefined} onBlur={(e) => open && !root.current?.contains(e.relatedTarget) && close(false)}>
      <button
        ref={button}
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={`${label}${current ? `: ${current.name}` : ''}`}
        onClick={() => (open ? close(false) : setOpen(true))}
        className={`flex min-h-[52px] w-full min-w-0 items-center gap-[11px] rounded-[14px] border bg-[var(--paper)] py-[7px] pl-2 pr-3 text-left hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${open ? 'border-[var(--coral-line)] shadow-[0_0_0_3px_var(--coral-soft)]' : 'border-[var(--line-2)]'}`}
      >
        <GlyphTile size={30}>
          <CurrentIcon className="h-4 w-4" aria-hidden="true" />
        </GlyphTile>
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          {current ? (
            <>
              <span className="flex min-w-0 items-center gap-2 text-[13.5px] font-semibold text-[var(--ink)]">
                <span className="truncate">{current.name}</span>
                {current.disk ? <DiskChip disk={current.disk} small /> : null}
              </span>
              <span className="truncate font-mono text-[11.5px] text-[var(--ink-2)]">{current.path}</span>
            </>
          ) : (
            <span className="text-[13.5px] text-[var(--ink-2)]">Choose a folder</span>
          )}
        </span>
        <ChevronRight className={`h-4 w-4 flex-shrink-0 text-[var(--ink-2)] ${open ? 'rotate-90' : ''}`} aria-hidden="true" />
      </button>
      {open ? (
        <div className="absolute left-0 top-[calc(100%+8px)] z-20 flex max-h-[420px] w-[min(520px,calc(100vw-2rem))] flex-col overflow-hidden rounded-[20px] border border-[var(--line)] bg-[var(--paper)] shadow-[var(--float)]" data-testid="folder-picker">
          <div className="flex items-center gap-2 border-b border-[var(--line)] px-3.5 py-2.5">
            <Search className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
            <input
              autoFocus
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-autocomplete="list"
              aria-activedescendant={items[at]?.id}
              aria-label="Find a folder, or type a path on the server"
              placeholder="Find a folder, or type a path on the server"
              className="min-w-0 flex-1 bg-transparent text-[13.5px] text-[var(--ink)] outline-none placeholder:text-[var(--ink-2)]"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setActive(0);
              }}
            />
          </div>
          {making ? (
            <form
              className="flex flex-col gap-2 p-3.5"
              onSubmit={(e) => {
                e.preventDefault();
                void create();
              }}
            >
              <label className="flex flex-col gap-1 text-[12.5px] font-medium text-[var(--ink)]">
                New folder on {making.disk.name}
                <input autoFocus className="h-9 rounded-xl border border-[var(--line-2)] bg-[var(--paper)] px-3 text-[13.5px]" value={name} onChange={(e) => setName(e.target.value)} placeholder="Name" />
              </label>
              {problem ? (
                <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
                  {problem}
                </p>
              ) : null}
              <div className="flex gap-2">
                <button type="submit" className={OUTLINE_BUTTON} disabled={busy || !folderPath(name)}>
                  Make the folder
                </button>
                <button type="button" className={OUTLINE_BUTTON} onClick={() => setMaking(null)}>
                  Cancel
                </button>
              </div>
            </form>
          ) : (
            <ul id={listId} role="listbox" aria-label={`${label}: where it is on your disks`} className="m-0 flex min-h-0 list-none flex-col overflow-y-auto p-0">
              {groups.map((g) => (
                <GroupView key={g.disk.serial} group={g} items={items} at={at} selected={source} canNew={!query.trim() && !!diskId(g, disks)} onChoose={choose} />
              ))}
              {typed ? (
                <li id={typedItem?.id} role="option" aria-selected={false} onMouseDown={(e) => e.preventDefault()} onClick={() => choose(typedItem)} className={`mx-2 mb-2 mt-1 flex min-h-[38px] cursor-pointer items-center gap-2.5 rounded-[11px] px-2.5 text-[13.5px] hover:bg-[var(--hover)] ${items[at]?.id === typedItem?.id ? 'bg-[var(--hover)]' : ''}`}>
                  <span className="min-w-0 truncate">Use “{typed.source}”</span>
                  <span className="ml-auto flex-shrink-0 text-xs text-[var(--ink-2)]">{typed.kind === 'bind' ? 'A path on the server' : 'A Docker store'}</span>
                </li>
              ) : null}
              {all.filter((g) => g.blocked).map((g) => (
                <li key={`${g.disk.serial}-off`} role="presentation">
                  <div role="group" aria-label={g.disk.name} aria-disabled="true" className="flex flex-wrap items-center gap-2 border-t border-[var(--line)] px-4 py-3 opacity-60">
                    <MapDiskJar disk={g.disk} size={20} />
                    <b className="text-[13.5px] font-[650] text-[var(--ink)]">{g.disk.name}</b>
                    <span className="ml-auto text-xs text-[var(--ink-2)]">{g.blocked}</span>
                  </div>
                </li>
              ))}
              {items.length === 0 ? <li role="presentation" className="px-4 py-3 text-[13px] text-[var(--ink-2)]">Nothing matches. Type a path on the server to use it.</li> : null}
            </ul>
          )}
        </div>
      ) : null}
    </div>
  );
}

function diskId(group: PickGroup, disks: readonly { serial: string; id: string }[] | undefined): string {
  return disks?.find((d) => d.serial === group.disk.serial)?.id ?? '';
}

function GroupView({ group, items, at, selected, canNew, onChoose }: { group: PickGroup; items: readonly Item[]; at: number; selected: string; canNew: boolean; onChoose: (item: Item) => void }) {
  const g = group;
  if (g.blocked) return null;
  const uses = [g.disk.use.includes('apps') ? (['appData', 'App data'] as const) : null, g.disk.use.includes('files') ? (['files', 'Files'] as const) : null].filter((u) => u !== null);
  const newItem = items.find((i) => i.type === 'new' && i.group.disk.serial === g.disk.serial);
  return (
    <li role="presentation" className="border-t border-[var(--line)] first:border-t-0">
      <div role="group" aria-label={g.disk.name} className="flex flex-col gap-0.5 px-2 pb-2 pt-2.5">
        <div className="flex flex-wrap items-center gap-2 px-2 pb-1.5">
          <MapDiskJar disk={g.disk} size={20} />
          <b className="text-[13.5px] font-[650] text-[var(--ink)]">{g.disk.name}</b>
          {uses.map((u) => (
            <KindTag key={u[0]} kind={u[0]}>
              {u[1]}
            </KindTag>
          ))}
          <span className="ml-auto">
            <DiskSpacePill disk={g.disk} />
          </span>
        </div>
        {g.options.map((o) => {
          const item = items.find((i) => i.type === 'option' && i.option.value === o.value);
          const Icon = optionIcon(o);
          const isActive = !!item && items[at]?.id === item.id;
          return (
            <div
              key={o.value}
              id={item?.id}
              role="option"
              aria-selected={o.value === selected}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => item && onChoose(item)}
              className={`flex min-h-[38px] cursor-pointer items-center gap-2.5 rounded-[11px] px-2.5 text-[13.5px] text-[var(--ink)] hover:bg-[var(--hover)] ${o.value === selected ? 'bg-[var(--coral-soft)] shadow-[inset_0_0_0_1px_var(--coral-line)]' : isActive ? 'bg-[var(--hover)]' : ''}`}
            >
              <Icon className="h-[18px] w-[18px] flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
              <span className="min-w-0 truncate">{o.name}</span>
              {o.note ? <span className="flex-shrink-0 text-xs text-[var(--ink-2)]">{o.note}</span> : null}
              <span className="ml-auto flex-shrink-0 text-[12.5px] tabular-nums text-[var(--ink-2)]">{o.bytes === null ? '' : formatBytes(o.bytes)}</span>
            </div>
          );
        })}
        {canNew && newItem ? (
          <div
            id={newItem.id}
            role="option"
            aria-selected={false}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => onChoose(newItem)}
            className={`flex min-h-[38px] cursor-pointer items-center gap-2.5 rounded-[11px] px-2.5 text-[13.5px] text-[var(--coral-ink)] hover:bg-[var(--hover)] ${items[at]?.id === newItem.id ? 'bg-[var(--hover)]' : ''}`}
          >
            <Plus className="h-[18px] w-[18px] flex-shrink-0" aria-hidden="true" />
            New folder on {g.disk.name}…
          </div>
        ) : null}
        {g.hint ? <p className="px-2.5 pt-0.5 text-xs text-[var(--ink-2)]">{g.hint}</p> : null}
      </div>
    </li>
  );
}
