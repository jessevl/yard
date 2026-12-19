/**
 * @file ListEditors.tsx
 * @description The small list editors of the Settings tab: published ports, devices and `yard.*` labels of one service. Each keeps its rows while they are typed and sends the whole list when a row loses focus, is added or is removed; a row that is not complete yet waits. The folders have their own editor.
 * Used by: ServiceSettingsCard.
 */
import type { LabelSetting, PortSetting } from '@/api';
import { Plus, X } from '@/icons/chrome';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { completePorts } from './settingsText';
import { CELL, useRows, type EditorProps } from './useRows';

export function RemoveButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" aria-label={label} onClick={onClick} className="grid h-8 w-8 flex-shrink-0 place-items-center rounded-[var(--radius-tree)] text-[var(--ink-2)] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
      <X className="h-4 w-4" aria-hidden="true" />
    </button>
  );
}

export function AddButton({ children, onClick }: { children: string; onClick: () => void }) {
  return (
    <button type="button" className={`${OUTLINE_BUTTON} h-8 self-start`} onClick={onClick}>
      <Plus className="h-4 w-4" aria-hidden="true" />
      {children}
    </button>
  );
}

export function PortsEditor({ service, rows: initial, save }: EditorProps<PortSetting>) {
  const { rows, setRows, problem, commit, edit, remove } = useRows(initial, (r) => save(completePorts(r)));
  return (
    <div className="flex flex-col gap-2" data-testid={`ports-${service}`}>
      {rows.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">Nothing is published; the other containers of the app can still reach it.</p> : null}
      {rows.map((row, index) => (
        <div key={index} className="flex flex-wrap items-center gap-2 max-md:flex-nowrap max-md:gap-1.5">
          <input aria-label={`${service} published port ${index + 1}`} className={`${CELL} w-24! max-md:w-[4.5rem]! max-md:min-w-0`} inputMode="numeric" placeholder="Host" value={row.host ?? ''} onChange={(e) => edit(index, { host: e.target.value })} onBlur={() => commit(rows)} />
          <span aria-hidden="true" className="text-[var(--ink-2)]">
            →
          </span>
          <input aria-label={`${service} container port ${index + 1}`} className={`${CELL} w-24! max-md:w-[4.5rem]! max-md:min-w-0`} inputMode="numeric" placeholder="Inside" value={row.container} onChange={(e) => edit(index, { container: e.target.value })} onBlur={() => commit(rows)} />
          <select
            aria-label={`${service} protocol ${index + 1}`}
            className={`${CELL} w-20! max-md:w-[4.5rem]! max-md:min-w-0`}
            value={row.proto}
            onChange={(e) => {
              const next = rows.map((r, i) => (i === index ? { ...r, proto: e.target.value as 'tcp' | 'udp' } : r));
              setRows(next);
              commit(next);
            }}
          >
            <option value="tcp">tcp</option>
            <option value="udp">udp</option>
          </select>
          {row.ip ? <span className="font-mono text-[11.5px] text-[var(--ink-2)]">only on {row.ip}</span> : null}
          <RemoveButton label={`Remove port ${row.host || row.container || index + 1} of ${service}`} onClick={() => remove(index)} />
        </div>
      ))}
      <AddButton onClick={() => setRows([...rows, { host: '', container: '', proto: 'tcp' }])}>Add a port</AddButton>
      {problem ? (
        <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          {problem}
        </p>
      ) : null}
    </div>
  );
}

export function DevicesEditor({ service, rows: initial, save }: EditorProps<string>) {
  const { rows, setRows, problem, commit, remove } = useRows(initial, (r) => save(r.map((d) => d.trim()).filter(Boolean)));
  return (
    <div className="flex flex-col gap-2" data-testid={`devices-${service}`}>
      {rows.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">No host devices are passed through.</p> : null}
      {rows.map((row, index) => (
        <div key={index} className="flex items-center gap-2">
          <input aria-label={`${service} device ${index + 1}`} className={`${CELL} font-mono text-[12.5px]`} placeholder="/dev/dri" value={row} onChange={(e) => setRows(rows.map((r, i) => (i === index ? e.target.value : r)))} onBlur={() => commit(rows)} />
          <RemoveButton label={`Remove device ${row || index + 1} of ${service}`} onClick={() => remove(index)} />
        </div>
      ))}
      <AddButton onClick={() => setRows([...rows, ''])}>Add a device</AddButton>
      {problem ? (
        <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          {problem}
        </p>
      ) : null}
    </div>
  );
}

export function LabelsEditor({ service, rows: initial, save }: EditorProps<LabelSetting>) {
  const { rows, setRows, problem, commit, edit, remove } = useRows(initial, (r) => save(r.filter((l) => l.key.trim() !== '')));
  return (
    <div className="flex flex-col gap-2" data-testid={`labels-${service}`}>
      {rows.length === 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">No yard.* labels. They name the app, point at its web port or mark a database.</p> : null}
      {rows.map((row, index) => (
        <div key={index} className="flex flex-wrap items-center gap-2">
          <input aria-label={`${service} label name ${index + 1}`} className={`${CELL} flex-[1_1_160px] font-mono text-[12.5px]`} placeholder="yard.web-port" value={row.key} onChange={(e) => edit(index, { key: e.target.value })} onBlur={() => commit(rows)} />
          <input aria-label={`${service} label value ${index + 1}`} className={`${CELL} flex-[1_1_160px]`} value={row.value} onChange={(e) => edit(index, { value: e.target.value })} onBlur={() => commit(rows)} />
          <RemoveButton label={`Remove label ${row.key || index + 1} of ${service}`} onClick={() => remove(index)} />
        </div>
      ))}
      <AddButton onClick={() => setRows([...rows, { key: 'yard.', value: '' }])}>Add a label</AddButton>
      {problem ? (
        <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
          {problem}
        </p>
      ) : null}
    </div>
  );
}
