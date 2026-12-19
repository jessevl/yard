/**
 * @file LinkedFoldersSection.tsx
 * @description "Folders Drift can see" in Drift's side panel: the Yard folders Drift shows read-only, one row each (folder, its disk, "Read-only in Drift") with a remove button, and an "Add a folder" menu of the other folders (share folders included). Any change recreates Drift as a job; the section shows the job's progress and its error. An older Drift is told to update first. Nothing is copied: one line says Drift shows the folders read-only and that "Copy into Drive" turns files into Drift files.
 * Used by: AppPanel.
 */
import { useEffect, useRef, useState } from 'react';
import type { App, Folder, LinkedFolder } from '@/api';
import { AlertTriangle, Folder as FolderIcon, Loader2, Plus, X } from '@/icons/chrome';
import { useFoldersStore } from '@/stores/foldersStore';
import { useLinkedStore } from '@/stores/linkedStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection } from '@/ui/Property';

function LinkedRow({ item, disabled, onRemove }: { item: LinkedFolder; disabled: boolean; onRemove: () => void }) {
  return (
    <div className="flex min-h-10 min-w-0 items-center gap-2.5 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-1.5 text-[13px]" data-testid={`linked-${item.id}`}>
      <FolderIcon className="h-[18px] w-[18px] flex-shrink-0 text-[var(--coral)]" aria-hidden="true" />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[var(--ink)]">{item.name}</span>
        <span className="block truncate text-[12px] text-[var(--ink-2)]">
          {item.diskName || 'Unknown disk'} · Read-only in Drift{item.available ? '' : ' · disk not ready'}
        </span>
      </span>
      <button type="button" aria-label={`Stop showing ${item.name} in Drift`} disabled={disabled} onClick={onRemove} className="flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-full text-[var(--ink-2)] hover:bg-[var(--paper-3)] disabled:opacity-50">
        <X className="h-4 w-4" aria-hidden="true" />
      </button>
    </div>
  );
}

function AddMenu({ options, disabled, onPick }: { options: readonly Folder[]; disabled: boolean; onPick: (folder: Folder) => void }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (event: MouseEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', away);
    return () => document.removeEventListener('mousedown', away);
  }, [open]);
  return (
    <div ref={root} className="relative">
      <button
        ref={trigger}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen((v) => !v)}
        className={`${OUTLINE_BUTTON} h-9 w-full gap-1.5 text-[13px]`}
      >
        <Plus className="h-4 w-4" aria-hidden="true" />
        Add a folder
      </button>
      {open ? (
        <div
          role="menu"
          aria-label="Folders to add"
          className="absolute left-0 right-0 z-10 mt-1 flex max-h-64 flex-col overflow-auto rounded-[13px] border border-[var(--line)] bg-[var(--paper)] p-1"
          onKeyDown={(event) => {
            if (event.key === 'Escape') {
              setOpen(false);
              trigger.current?.focus();
            }
          }}
        >
          {options.length === 0 ? <p className="px-3 py-2 text-[12.5px] text-[var(--ink-2)]">Every folder is already linked.</p> : null}
          {options.map((folder) => (
            <button
              key={folder.id}
              type="button"
              role="menuitem"
              disabled={!folder.available}
              onClick={() => {
                setOpen(false);
                onPick(folder);
              }}
              className="flex min-h-9 flex-col items-start rounded-[9px] px-3 py-1.5 text-left text-[13px] hover:bg-[var(--paper-3)] disabled:opacity-50"
            >
              <span className="text-[var(--ink)]">{folder.name}</span>
              <span className="text-[12px] text-[var(--ink-2)]">
                {folder.diskName}
                {folder.available ? '' : ' · disk not ready'}
              </span>
            </button>
          ))}
        </div>
      ) : null}
    </div>
  );
}

export function LinkedFoldersSection({ app }: { app: App }) {
  const id = app.slug === 'drift' ? 'drift' : null;
  const data = useLinkedStore((s) => (id ? s.apps[id] : undefined));
  const busy = useLinkedStore((s) => s.busy);
  const job = useLinkedStore((s) => s.job);
  const error = useLinkedStore((s) => (id ? (s.errors[id] ?? '') : ''));
  const folders = useFoldersStore((s) => s.folders);
  useEffect(() => {
    if (!id) return;
    void useLinkedStore.getState().load(id);
    void useFoldersStore.getState().load();
  }, [id]);
  if (!id || !data) return null;

  const working = busy === id;
  const linked = new Set(data.folders);
  const options = (folders ?? []).filter((f) => !linked.has(f.id));
  const change = (next: string[]) => void useLinkedStore.getState().change(id, next);
  return (
    <PanelSection title="Folders Drift can see">
      {data.linked.map((item) => (
        <LinkedRow key={item.id} item={item} disabled={busy !== null} onRemove={() => change(data.folders.filter((f) => f !== item.id))} />
      ))}
      {data.linked.length === 0 ? <PanelNote>No folders linked yet.</PanelNote> : null}
      <AddMenu options={options} disabled={busy !== null || data.outdated} onPick={(f) => change([...data.folders, f.id])} />
      {working ? (
        <p role="status" aria-live="polite" className="flex items-start gap-2 text-[12.5px] text-[var(--ink)]">
          <Loader2 className="mt-0.5 h-4 w-4 flex-shrink-0 animate-spin" aria-hidden="true" />
          Restarting Drift{job?.message ? ` · ${job.message}` : '…'}
        </p>
      ) : null}
      {data.outdated ? (
        <p role="status" className="flex items-start gap-2 text-[12.5px] text-[var(--ink)]">
          <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" style={{ color: 'var(--hue-orange-ink)' }} />
          Update Drift first: this version cannot show linked folders (it needs {data.since} or later).
        </p>
      ) : null}
      <ErrorLine message={error || null} />
      <PanelNote>Drift shows these folders read-only; nothing is copied. &ldquo;Copy into Drive&rdquo; in Drift makes Drift files of them.</PanelNote>
    </PanelSection>
  );
}
