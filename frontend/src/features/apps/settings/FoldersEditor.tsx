/**
 * @file FoldersEditor.tsx
 * @description The Folders group of a service's settings: each row is the path inside the app (an input), an arrow, the disk-aware folder picker, a Read-only switch and a remove button. A row waits until both sides are set, then the whole list is sent. Removing a folder only stops using it; the files stay where they are. A host path or a Docker store's name typed in the picker still works.
 * Used by: ServiceSettingsCard.
 */
import type { App, FolderSetting } from '@/api';
import { Plus } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { SwitchButton } from '@/ui/moves/SwitchButton';
import { FolderPicker } from './FolderPicker';
import { RemoveButton } from './ListEditors';
import { completeFolders } from './settingsText';
import { CELL, useRows, type EditorProps } from './useRows';

export function FoldersEditor({ service, rows: initial, save, app }: EditorProps<FolderSetting> & { app: Pick<App, 'slug' | 'name'> }) {
  const { rows, setRows, problem, commit, edit, remove } = useRows(initial, (r) => save(completeFolders(r)));
  const change = (index: number, patch: Partial<FolderSetting>) => {
    const next = rows.map((r, i) => (i === index ? { ...r, ...patch } : r));
    setRows(next);
    commit(next);
  };
  return (
    <div className="flex flex-col gap-2.5" data-testid={`folders-${service}`}>
      {rows.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">This container uses no folders on your disks.</p> : null}
      {rows.length > 0 ? (
        <div className="hidden grid-cols-[170px_16px_minmax(0,1fr)] gap-2.5 text-[10.5px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)] md:grid" aria-hidden="true">
          <span>Inside the app</span>
          <span />
          <span>On your disks</span>
        </div>
      ) : null}
      {rows.map((row, index) => (
        <div key={index} className="grid grid-cols-1 items-center gap-2.5 md:grid-cols-[170px_16px_minmax(0,1fr)_auto_34px]" data-testid={`folder-row-${index}`}>
          <input aria-label={`${service} path inside ${index + 1}`} className={`${CELL} h-11 font-mono text-[12.5px]`} placeholder="/data" value={row.target} onChange={(e) => edit(index, { target: e.target.value })} onBlur={() => commit(rows)} />
          <span aria-hidden="true" className="hidden text-[var(--ink-2)] md:block">
            →
          </span>
          <FolderPicker source={row.source} kind={row.kind} app={app} label={`${service} folder ${index + 1}`} onPick={(source, kind) => change(index, { source, kind })} />
          <span className="inline-flex items-center gap-2 whitespace-nowrap text-[12.5px] text-[var(--ink-2)]">
            <SwitchButton label={`${service} read-only ${index + 1}`} checked={row.readOnly} onChange={(readOnly) => change(index, { readOnly })} />
            Read-only
          </span>
          <RemoveButton label={`Stop using ${row.target || row.source || `folder ${index + 1}`} in ${service}`} onClick={() => remove(index)} />
        </div>
      ))}
      <button type="button" className={`${OUTLINE_BUTTON} h-8 self-start`} onClick={() => setRows([...rows, { source: '', target: '', readOnly: false, kind: 'bind' }])}>
        <Plus className="h-4 w-4" aria-hidden="true" />
        Add a folder
      </button>
      {problem ? (
        <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          {problem}
        </p>
      ) : null}
    </div>
  );
}
