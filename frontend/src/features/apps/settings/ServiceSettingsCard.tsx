/**
 * @file ServiceSettingsCard.tsx
 * @description One container's settings in the Settings tab: when it restarts, its memory and CPU limits, the ports it publishes, the folders it uses, each picked from your disks, devices passed through (a GPU reserved in the file is shown, and changed in the Compose tab), its environment with secrets masked, and its yard.* labels. Every change goes to the draft, not to the running app; the page's Save and redeploy applies them together.
 * Used by: SettingsTab.
 */
import { useState } from 'react';
import type { App, EnvChange, ServiceSettings, SettingsChange } from '@/api';
import { Card, CardHeader, Kicker } from '@/ui/Card';
import { INPUT_CLASS } from '@/ui/fields';
import { FoldersEditor } from './FoldersEditor';
import { DevicesEditor, LabelsEditor, PortsEditor } from './ListEditors';
import { EnvEditor } from './EnvEditor';
import { envChangesOf, normalizeMemory } from './settingsText';

const RESTART: readonly { value: string; label: string }[] = [
  { value: '', label: 'Not set (never restarts by itself)' },
  { value: 'no', label: 'No' },
  { value: 'always', label: 'Always' },
  { value: 'unless-stopped', label: 'Unless I stopped it' },
  { value: 'on-failure', label: 'Only after a crash' },
];

function Group({ title, help, children }: { title: string; help?: string; children: React.ReactNode }) {
  return (
    <section className="flex flex-col gap-2 border-t border-[var(--line)] pt-3" aria-label={title}>
      <Kicker as="h3">{title}</Kicker>
      {help ? <p className="text-[12.5px] text-[var(--ink-2)]">{help}</p> : null}
      {children}
    </section>
  );
}

function Limit({ label, value, placeholder, help, save }: { label: string; value: string; placeholder: string; help: string; save: (text: string) => Promise<string | null> }) {
  const [text, setText] = useState(value);
  const [problem, setProblem] = useState<string | null>(null);
  const id = `limit-${label.replace(/\s+/g, '-').toLowerCase()}-${placeholder}`;
  return (
    <div className="flex min-w-0 flex-[1_1_200px] flex-col gap-1">
      <label htmlFor={id} className="text-[12.5px] font-[550] text-[var(--ink)]">
        {label}
      </label>
      <input
        id={id}
        className={`${INPUT_CLASS} h-8`}
        value={text}
        placeholder={placeholder}
        aria-invalid={problem ? true : undefined}
        onChange={(e) => setText(e.target.value)}
        onBlur={() => {
          if (text.trim() === value) return;
          void save(text).then(setProblem);
        }}
      />
      <p className="text-xs text-[var(--ink-2)]">{problem ?? help}</p>
    </div>
  );
}

export function ServiceSettingsCard({ service, change, app }: { service: ServiceSettings; change: (change: SettingsChange) => Promise<string | null>; app: Pick<App, 'slug' | 'name'> }) {
  const send = (patch: Omit<SettingsChange, 'service'>) => change({ service: service.name, ...patch });
  const [restartProblem, setRestartProblem] = useState<string | null>(null);
  const known = RESTART.some((r) => r.value === service.restart);
  const id = `restart-${service.name}`;

  return (
    <Card label={`${service.name} settings`}>
      <CardHeader title={service.name} meta={service.image} />
      {service.locked > 0 ? <p className="text-[12.5px] text-[var(--ink-2)]">{service.locked} {service.locked === 1 ? 'entry is' : 'entries are'} written in a form this tab does not edit. {service.locked === 1 ? 'It is' : 'They are'} kept as is; change {service.locked === 1 ? 'it' : 'them'} in the Compose tab.</p> : null}
      <div className="flex flex-wrap items-start gap-3">
        <div className="flex min-w-0 flex-[1_1_220px] flex-col gap-1">
          <label htmlFor={id} className="text-[12.5px] font-[550] text-[var(--ink)]">
            Restart
          </label>
          <select
            id={id}
            className={`${INPUT_CLASS} h-8`}
            value={service.restart}
            onChange={(e) => void send({ restart: e.target.value }).then(setRestartProblem)}
          >
            {known ? null : <option value={service.restart}>{service.restart}</option>}
            {RESTART.map((r) => (
              <option key={r.value} value={r.value}>
                {r.label}
              </option>
            ))}
          </select>
          {restartProblem ? <p className="text-xs" style={{ color: 'var(--hue-red-ink)' }}>{restartProblem}</p> : <p className="text-xs text-[var(--ink-2)]">If the app stops or the server restarts.</p>}
        </div>
        <Limit label="Memory limit" value={service.memLimit} placeholder="512m" help="Empty means no limit. Use m or g." save={(t) => send({ memLimit: normalizeMemory(t) })} />
        <Limit label="CPU limit" value={service.cpus} placeholder="1.5" help="Number of CPUs. Empty means no limit." save={(t) => send({ cpus: t.trim() })} />
      </div>

      <Group title="Ports" help="The port on this server, then the port inside the container.">
        <PortsEditor service={service.name} rows={service.ports} save={(ports) => send({ ports })} />
      </Group>
      <Group title="Folders" help="What the app sees, and where it is on your disks. Removing one only stops using it; the files stay.">
        <FoldersEditor service={service.name} rows={service.folders} app={app} save={(folders) => send({ folders })} />
      </Group>
      <Group title="Devices" help={service.gpu ? 'A GPU is reserved for this container. Change that in the Compose tab.' : 'Host devices passed through, such as /dev/dri for hardware video.'}>
        <DevicesEditor service={service.name} rows={service.devices} save={(devices) => send({ devices })} />
      </Group>
      <Group title="Environment" help="Secrets are never shown. Replacing or generating one stores it in .env, sealed by Yard.">
        <EnvEditor service={service.name} env={service.env} save={(rows) => send({ env: envChangesOf(rows) as EnvChange[] })} />
      </Group>
      <Group title="Labels" help="Only yard.* labels are listed here.">
        <LabelsEditor service={service.name} rows={service.labels} save={(labels) => send({ labels })} />
      </Group>
    </Card>
  );
}
