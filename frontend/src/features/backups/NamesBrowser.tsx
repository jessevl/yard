/**
 * @file NamesBrowser.tsx
 * @description A restore point shown by the names of its files: the workspace, breadcrumbs, folders and files with an icon, their size and date, ticks to choose several, a Trash switch, and pages and task lists shown but not choosable. It reads through the names store; "Show stored files" gives the person the raw list.
 * Used by: RestorePanel.
 */
import { useEffect } from 'react';
import type { NameEntry, NamesAnswer } from '@/api';
import { ChevronRight } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useRestoreNamesStore } from '@/stores/restoreNamesStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { SelectField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote } from '@/ui/Property';
import { SwitchButton } from '@/ui/moves/SwitchButton';
import { fileKind } from './fileKind';
import { KIND_ICON } from './kindIcons';

/** "3 Mar 2026", the way a file's date reads in a list. */
function shortDate(iso: string | undefined): string {
  if (!iso) return '';
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
}

function plural(n: number, one: string, many: string): string {
  return `${n.toLocaleString('en-GB')} ${n === 1 ? one : many}`;
}

/** The second line of a row: what it holds, how big, from when. */
function metaOf(e: NameEntry, trash: boolean): string {
  if (e.kind === 'native') return 'Page or task list · comes back with a full restore of the app';
  const when = trash && e.note ? `deleted ${shortDate(e.note)}` : shortDate(e.modified);
  if (e.kind === 'dir') {
    const held = e.files ? `${plural(e.files, 'file', 'files')} · ${formatBytes(e.size)}` : 'Empty folder';
    return [held, when].filter(Boolean).join(' · ');
  }
  return [formatBytes(e.size), when].filter(Boolean).join(' · ');
}

function Crumbs({ dir, onOpen, root }: { dir: string; onOpen: (dir: string) => void; root: string }) {
  const parts = dir.split('/').filter(Boolean);
  return (
    <nav aria-label="Location" className="flex min-w-0 flex-wrap items-center gap-0.5 text-[13px]">
      {[{ name: root, path: '' }, ...parts.map((name, i) => ({ name, path: parts.slice(0, i + 1).join('/') }))].map((c, i, all) => (
        <span key={c.path} className="flex min-w-0 items-center gap-0.5">
          {i > 0 ? <ChevronRight className="h-3.5 w-3.5 flex-shrink-0 text-[var(--ink-3)]" aria-hidden="true" /> : null}
          {i === all.length - 1 ? (
            <span aria-current="page" className="max-w-[16rem] truncate font-[650] text-[var(--ink)]">{c.name}</span>
          ) : (
            <button type="button" onClick={() => onOpen(c.path)} className="max-w-[12rem] truncate rounded-sm px-1 text-[var(--ink-2)] hover:text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
              {c.name}
            </button>
          )}
        </span>
      ))}
    </nav>
  );
}

function EntryRow({ e, chosen, trash, onToggle, onOpen }: { e: NameEntry; chosen: boolean; trash: boolean; onToggle: () => void; onOpen: () => void }) {
  const Icon = KIND_ICON[e.kind === 'native' ? 'document' : fileKind(e.name, e.kind === 'dir' ? 'dir' : 'file')];
  const muted = !e.restorable;
  return (
    <li
      title={e.path}
      data-testid={`name-${e.path}`}
      className={`flex min-h-14 items-center gap-3 rounded-[var(--radius-tree)] border px-3 py-2 ${chosen ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper-2)]'}`}
    >
      {e.restorable ? (
        <input type="checkbox" aria-label={`Choose ${e.name}`} checked={chosen} onChange={onToggle} className="h-5 w-5 flex-shrink-0 accent-[var(--coral-strong)]" />
      ) : (
        <span className="h-5 w-5 flex-shrink-0" aria-hidden="true" />
      )}
      <span className={`flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-[11px] bg-[var(--paper-3)] ${muted ? 'text-[var(--ink-3)]' : 'text-[var(--ink-2)]'}`}>
        <Icon className="h-[18px] w-[18px]" aria-hidden="true" />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        {e.kind === 'dir' ? (
          <button type="button" onClick={onOpen} className="w-full truncate rounded-sm text-left text-[14px] font-[550] text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
            {e.name}
          </button>
        ) : (
          <span className={`truncate text-[14px] font-[550] ${muted ? 'text-[var(--ink-2)]' : 'text-[var(--ink)]'}`}>{e.name}</span>
        )}
        <span className="truncate text-xs text-[var(--ink-2)]">{metaOf(e, trash)}</span>
      </span>
    </li>
  );
}

interface Props {
  destination: string;
  snapshot: string;
  names: NamesAnswer;
  /** Switches to the raw stored files. */
  onShowStored: () => void;
}

export function NamesBrowser({ destination, snapshot, names, onShowStored }: Props) {
  const s = useRestoreNamesStore();
  const workspace = names.workspaces.find((w) => w.id === s.workspace) ?? names.workspaces[0];
  // Choosing a restore point or leaving the browser forgets what was ticked there.
  useEffect(() => () => useRestoreNamesStore.getState().clearChosen(), [snapshot]);
  const open = (dir: string) => void s.open(destination, snapshot, dir);
  const restorable = (s.entries ?? []).filter((e) => e.restorable);
  const allChosen = restorable.length > 0 && restorable.every((e) => s.chosen.includes(e.path));
  const hasNative = (s.entries ?? []).some((e) => e.kind === 'native');

  return (
    <div className="flex flex-col gap-2.5" data-testid="names-browser">
      {names.workspaces.length > 1 ? (
        <SelectField label="Workspace" value={workspace?.id ?? ''} onChange={(ev) => void s.setWorkspace(destination, snapshot, ev.target.value)}>
          {names.workspaces.map((w) => (
            <option key={w.id} value={w.id}>
              {w.name} · {plural(w.files, 'file', 'files')}
            </option>
          ))}
        </SelectField>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <Crumbs dir={s.dir} onOpen={open} root={workspace?.name ?? 'Files'} />
        <label className="flex flex-shrink-0 items-center gap-2 text-[13px] text-[var(--ink-2)]">
          <SwitchButton checked={s.trash} onChange={(on) => void s.setTrash(destination, snapshot, on)} label="Trash" />
          Trash
        </label>
      </div>
      <ErrorLine message={s.error} />
      {s.entries === null ? <PanelNote>Reading the names…</PanelNote> : null}
      {s.entries?.length === 0 && !s.error ? <PanelNote>{s.trash ? 'Nothing in the trash here.' : 'Nothing here.'}</PanelNote> : null}
      {restorable.length > 1 ? (
        <div>
          <button type="button" className={OUTLINE_BUTTON} onClick={() => (allChosen ? s.clearChosen() : restorable.filter((e) => !s.chosen.includes(e.path)).forEach((e) => s.toggle(e.path)))}>
            {allChosen ? 'Choose none' : 'Choose all'}
          </button>
        </div>
      ) : null}
      <ul aria-label="Files in the restore point" className="m-0 flex list-none flex-col gap-1 p-0">
        {s.entries?.map((e) => (
          <EntryRow key={e.path} e={e} trash={s.trash} chosen={s.chosen.includes(e.path)} onToggle={() => s.toggle(e.path)} onOpen={() => open(e.path)} />
        ))}
      </ul>
      {s.truncated ? <PanelNote>Showing the first {s.entries?.length.toLocaleString('en-GB')} of {s.total.toLocaleString('en-GB')}. Open a folder to see the rest.</PanelNote> : null}
      {hasNative ? <PanelNote>Pages and task lists are listed but cannot be chosen: they come back with a full restore of the app.</PanelNote> : null}
      <div>
        <button type="button" onClick={onShowStored} className="rounded-sm text-[13px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
          Show stored files
        </button>
      </div>
    </div>
  );
}
