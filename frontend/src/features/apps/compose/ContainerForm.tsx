/**
 * @file ContainerForm.tsx
 * @description The single-container form: image, ports, folders, environment, restart policy, resource limits, GPU and devices. Yard writes it as a one-service compose file, so the app is a normal compose app afterwards; the analysis on the right and the file Yard made below show exactly what will run. It uses the editor's fields and the boards' buttons.
 * Used by: the New app page.
 */
import { useState, type InputHTMLAttributes, type ReactNode } from 'react';
import type { ContainerForm as Form } from '@/api';
import { X } from '@/icons/chrome';
import { OUTLINE_BUTTON, TOOL_BUTTON } from '@/ui/controls';
import { INPUT_CLASS, SelectField, TextField } from '@/ui/fields';

interface Props {
  form: Form;
  onChange: (form: Form) => void;
}

function Group({ title, add, onAdd, children }: { title: string; add: string; onAdd: () => void; children: ReactNode }) {
  return (
    <fieldset className="flex min-w-0 flex-col gap-2">
      <legend className="mb-1 text-[12.5px] font-medium text-[var(--ink-2)]">{title}</legend>
      {children}
      <button type="button" className={`${OUTLINE_BUTTON} h-8 self-start`} onClick={onAdd}>
        {add}
      </button>
    </fieldset>
  );
}

function RemoveRow({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button type="button" aria-label={label} className={TOOL_BUTTON} onClick={onClick}>
      <X className="h-4 w-4" aria-hidden="true" />
    </button>
  );
}

/** A text field that keeps what was typed ('1.' or '/dev/a,') while the form holds the parsed value. */
function RawField({ initial, onText, ...rest }: { initial: string; onText: (raw: string) => void; label: string; help?: ReactNode } & Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange' | 'value'>) {
  const [raw, setRaw] = useState(initial);
  return (
    <TextField
      {...rest}
      value={raw}
      onChange={(e) => {
        setRaw(e.target.value);
        onText(e.target.value);
      }}
    />
  );
}

function replaceAt<T>(list: readonly T[], index: number, value: T): T[] {
  return list.map((item, i) => (i === index ? value : item));
}

function dropAt<T>(list: readonly T[], index: number): T[] {
  return list.filter((_, i) => i !== index);
}

const num = (text: string): number => {
  const n = Number.parseInt(text, 10);
  return Number.isFinite(n) && n > 0 ? n : 0;
};

export function ContainerForm({ form, onChange }: Props) {
  const set = (patch: Partial<Form>) => onChange({ ...form, ...patch });
  return (
    <div className="flex flex-col gap-4" data-testid="container-form">
      <div className="grid gap-3 sm:grid-cols-2">
        <TextField label="Image" value={form.image} placeholder="ghcr.io/example/app:1.2.3" spellCheck={false} autoComplete="off" onChange={(e) => set({ image: e.target.value.trim() })} help="Pin a tag so updates happen when you choose." />
        <SelectField label="Restart policy" value={form.restart} onChange={(e) => set({ restart: e.target.value })}>
          <option value="unless-stopped">Unless stopped</option>
          <option value="always">Always</option>
          <option value="on-failure">On failure</option>
          <option value="no">Never</option>
        </SelectField>
      </div>

      <Group title="Ports" add="Add a port" onAdd={() => set({ ports: [...form.ports, { host: 0, container: 0, proto: 'tcp' }] })}>
        {form.ports.map((port, i) => (
          <div key={i} className="flex items-end gap-2">
            <TextField label={`Port ${i + 1} on the server`} inputMode="numeric" value={port.host || ''} onChange={(e) => set({ ports: replaceAt(form.ports, i, { ...port, host: num(e.target.value) }) })} />
            <TextField label={`Port ${i + 1} in the container`} inputMode="numeric" value={port.container || ''} onChange={(e) => set({ ports: replaceAt(form.ports, i, { ...port, container: num(e.target.value) }) })} />
            <div className="w-[84px] flex-shrink-0">
              <SelectField label={`Port ${i + 1} protocol`} value={port.proto} onChange={(e) => set({ ports: replaceAt(form.ports, i, { ...port, proto: e.target.value === 'udp' ? 'udp' : 'tcp' }) })}>
                <option value="tcp">TCP</option>
                <option value="udp">UDP</option>
              </SelectField>
            </div>
            <RemoveRow label={`Remove port ${i + 1}`} onClick={() => set({ ports: dropAt(form.ports, i) })} />
          </div>
        ))}
      </Group>

      <Group title="Folders" add="Add a folder" onAdd={() => set({ folders: [...form.folders, { path: '', target: '', readOnly: false }] })}>
        {form.folders.map((folder, i) => (
          <div key={i} className="flex flex-wrap items-end gap-2">
            <div className="min-w-[160px] flex-[2_1_200px]">
              <TextField label={`Folder ${i + 1} on the server`} value={folder.path} placeholder="/mnt/data1/app" spellCheck={false} onChange={(e) => set({ folders: replaceAt(form.folders, i, { ...folder, path: e.target.value }) })} />
            </div>
            <div className="min-w-[140px] flex-[1_1_160px]">
              <TextField label={`Folder ${i + 1} in the container`} value={folder.target} placeholder="/data" spellCheck={false} onChange={(e) => set({ folders: replaceAt(form.folders, i, { ...folder, target: e.target.value }) })} />
            </div>
            <label className="flex h-9 items-center gap-1.5 text-[13px] text-[var(--ink)]">
              <input type="checkbox" checked={folder.readOnly} onChange={(e) => set({ folders: replaceAt(form.folders, i, { ...folder, readOnly: e.target.checked }) })} />
              Read-only
            </label>
            <RemoveRow label={`Remove folder ${i + 1}`} onClick={() => set({ folders: dropAt(form.folders, i) })} />
          </div>
        ))}
      </Group>

      <Group title="Environment" add="Add a variable" onAdd={() => set({ env: [...form.env, { name: '', value: '', secret: false, generate: false }] })}>
        {form.env.map((entry, i) => (
          <div key={i} className="flex flex-wrap items-end gap-2">
            <div className="min-w-[140px] flex-[1_1_160px]">
              <TextField label={`Variable ${i + 1} name`} value={entry.name} spellCheck={false} onChange={(e) => set({ env: replaceAt(form.env, i, { ...entry, name: e.target.value.trim() }) })} />
            </div>
            <div className="min-w-[140px] flex-[2_1_200px]">
              <label className="sr-only" htmlFor={`env-value-${i}`}>{`Variable ${i + 1} value`}</label>
              <span className="mb-1 block text-[12.5px] font-medium text-[var(--ink-2)]" aria-hidden="true">
                Value
              </span>
              <input
                id={`env-value-${i}`}
                type={entry.secret ? 'password' : 'text'}
                autoComplete="off"
                disabled={entry.generate}
                placeholder={entry.generate ? 'A random value' : ''}
                value={entry.generate ? '' : entry.value}
                className={INPUT_CLASS}
                onChange={(e) => set({ env: replaceAt(form.env, i, { ...entry, value: e.target.value }) })}
              />
            </div>
            <label className="flex h-9 items-center gap-1.5 text-[13px] text-[var(--ink)]">
              <input type="checkbox" checked={entry.secret} onChange={(e) => set({ env: replaceAt(form.env, i, { ...entry, secret: e.target.checked, generate: e.target.checked ? entry.generate : false }) })} />
              Secret
            </label>
            {entry.secret ? (
              <label className="flex h-9 items-center gap-1.5 text-[13px] text-[var(--ink)]">
                <input type="checkbox" checked={entry.generate} onChange={(e) => set({ env: replaceAt(form.env, i, { ...entry, generate: e.target.checked }) })} />
                Generate
              </label>
            ) : null}
            <RemoveRow label={`Remove variable ${i + 1}`} onClick={() => set({ env: dropAt(form.env, i) })} />
          </div>
        ))}
      </Group>

      <div className="grid gap-3 sm:grid-cols-2">
        <TextField label="Memory limit" value={form.memLimit ?? ''} placeholder="512m, 2g" spellCheck={false} onChange={(e) => set({ memLimit: e.target.value.trim() || undefined })} help="Leave empty for no limit." />
        <RawField label="CPUs" inputMode="decimal" initial={form.cpus ? String(form.cpus) : ''} placeholder="1.5" onText={(raw) => set({ cpus: Number.parseFloat(raw) > 0 ? Number.parseFloat(raw) : undefined })} help="Leave empty for no limit." />
      </div>
      <RawField label="Devices" initial={form.devices.join(', ')} placeholder="/dev/dri, /dev/ttyUSB0" spellCheck={false} onText={(raw) => set({ devices: raw.split(',').map((d) => d.trim()).filter(Boolean) })} help="Passed through to the container, separated by commas." />
      <label className="flex items-center gap-2 text-[13.5px] text-[var(--ink)]">
        <input type="checkbox" checked={form.gpu} onChange={(e) => set({ gpu: e.target.checked })} />
        Pass the GPU through
      </label>
    </div>
  );
}
