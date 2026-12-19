/**
 * @file FoundPanel.tsx
 * @description "What Yard found": whether the file is valid and how many containers it has, each container with its role, the web port Yard would put behind a name, the folders the file uses (and the ones Yard will create), named volumes, the variables that need a value (type one or let Yard generate a random secret, stored sealed and written to a private .env), and the worth-a-look warnings, each with a button to jump to its line. Errors come first and say which line they are on.
 * Used by: the New app page and the Compose tab.
 */
import { AppLink } from '@frameer/shell/AppLink';
import { useEffect } from 'react';
import type { Analysis, AnalysisIssue, AnalysisVariable, EnvEntry } from '@/api';
import { AlertTriangle, Check, Database, Folder } from '@/icons/chrome';
import type { EnvEdit } from '@/lib/composeDraft';
import { formatBytes } from '@/lib/format';
import { placementLine } from '@/lib/storageMapText';
import { useStorageMap } from '@/lib/useStorageMap';
import { useDisksStore } from '@/stores/disksStore';
import { Card, CardHeader, Kicker } from '@/ui/Card';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { INPUT_CLASS } from '@/ui/fields';
import { roleText } from './roleText';

interface FoundPanelProps {
  analysis: Analysis | null;
  analyzing: boolean;
  analyzeError: string | null;
  edits: Readonly<Record<string, EnvEdit | undefined>>;
  base: readonly EnvEntry[];
  onEdit: (name: string, edit: EnvEdit | null) => void;
  onReveal: (line: number) => void;
  /** The analysis is of the single-container form: no file to paste, no lines to point at, the words talk about the form. */
  form?: boolean;
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section aria-label={title} className="flex flex-col gap-1.5">
      <Kicker as="h3">{title}</Kicker>
      {children}
    </section>
  );
}

function LineButton({ issue, onReveal }: { issue: AnalysisIssue; onReveal?: (line: number) => void }) {
  if (!issue.line || !onReveal) return null;
  return (
    <button type="button" onClick={() => onReveal(issue.line ?? 1)} className="flex-shrink-0 rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
      Line {issue.line}
    </button>
  );
}

/** Where the ports that are taken are listed (Network, Interfaces), so a person can see who holds one and pick a free one. */
export function PortsInUseLink() {
  return (
    <AppLink href="/network/interfaces" className="flex-shrink-0 rounded-md text-[12.5px] font-medium underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
      See ports in use
    </AppLink>
  );
}

function Issue({ issue, tone, onReveal, form = false }: { issue: AnalysisIssue; tone: 'bad' | 'warn'; onReveal?: (line: number) => void; form?: boolean }) {
  const hue = tone === 'bad' ? 'red' : 'orange';
  return (
    <li className="flex items-start gap-2 rounded-[var(--radius-tree)] px-2.5 py-2 text-[13px]" style={{ background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` }}>
      <AlertTriangle className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
      <span className="min-w-0 flex-1">
        <span className="sr-only">{tone === 'bad' ? 'Error: ' : 'Warning: '}</span>
        {form ? issue.message.replace(' in this file', '') : issue.message}
      </span>
      {issue.code === 'port-in-use' ? <PortsInUseLink /> : null}
      <LineButton issue={issue} onReveal={onReveal} />
    </li>
  );
}

export function Variable({ variable, edit, held, onEdit }: { variable: AnalysisVariable; edit: EnvEdit | undefined; held: boolean; onEdit: (name: string, edit: EnvEdit | null) => void }) {
  const generated = edit?.generate === true;
  return (
    <li className="flex flex-wrap items-center gap-2" data-testid={`variable-${variable.name}`}>
      <label htmlFor={`var-${variable.name}`} className="min-w-0 flex-[1_1_120px] truncate font-mono text-[12.5px] text-[var(--ink)]">
        {variable.name}
      </label>
      <input
        id={`var-${variable.name}`}
        type={variable.secret ? 'password' : 'text'}
        autoComplete="off"
        value={generated ? '' : (edit?.value ?? '')}
        disabled={generated}
        placeholder={generated ? 'A random value' : held ? 'Kept as it is' : 'Value'}
        onChange={(event) => onEdit(variable.name, event.target.value === '' ? null : { value: event.target.value, generate: false })}
        className={`${INPUT_CLASS} h-8 flex-[2_1_140px]`}
      />
      {variable.generate || variable.secret ? (
        <button type="button" aria-pressed={generated} onClick={() => onEdit(variable.name, generated ? null : { value: '', generate: true })} className={`${OUTLINE_BUTTON} h-8`}>
          {generated ? 'Generated' : 'Generate'}
        </button>
      ) : null}
    </li>
  );
}

export function FoundPanel({ analysis, analyzing, analyzeError, edits, base, onEdit, onReveal, form = false }: FoundPanelProps) {
  const status = !analysis
    ? analyzing
      ? form
        ? 'Checking the form…'
        : 'Reading the file…'
      : 'Nothing to check yet'
    : analysis.valid
      ? form
        ? 'Ready to deploy'
        : `Valid · ${analysis.services.length} ${analysis.services.length === 1 ? 'container' : 'containers'}`
      : form
        ? 'The form has problems'
        : 'The file has errors';
  const missing = analysis?.variables.filter((v) => v.status === 'missing') ?? [];
  const folders = analysis?.folders.filter((f) => f.kind !== 'system') ?? [];
  // Where each folder lands: the disk by its mount, with its use and free space, and whether a backup holds it.
  const { map } = useStorageMap();
  const disks = useDisksStore((s) => s.list?.disks);
  useEffect(() => {
    if (!useDisksStore.getState().list) void useDisksStore.getState().load();
  }, []);

  return (
    <Card label="What Yard found" className="gap-4">
      <CardHeader title="What Yard found" meta={<span aria-live="polite">{status}</span>} />
      {analyzeError ? (
        <p role="alert" className="text-[13px]" style={{ color: 'var(--hue-red-ink)' }}>
          {analyzeError}
        </p>
      ) : null}
      {!analysis ? (
        <p className="text-[13px] text-[var(--ink-2)]">
          {form ? 'Fill in the image to run. Yard will say here what it creates, where the app answers and where its files go.' : 'Paste or write a compose file and Yard will say what it runs, what it needs and what to look at.'}
        </p>
      ) : (
        <>
          {form && analysis.valid ? (
            <Section title="What Yard will do">
              <p className="text-[13px] text-[var(--ink)]">Yard downloads the image, starts it as its own app and keeps the app’s files in a folder of its own, so you can change it later from the app’s page.</p>
            </Section>
          ) : null}

          {analysis.errors.length > 0 ? (
            <Section title="Errors">
              <ul className="flex flex-col gap-1.5">
                {analysis.errors.map((issue, i) => (
                  <Issue key={`${issue.code}-${i}`} issue={issue} tone="bad" onReveal={form ? undefined : onReveal} form={form} />
                ))}
              </ul>
            </Section>
          ) : null}

          {analysis.services.length > 0 ? (
            <Section title="Containers">
              <ul className="flex flex-col gap-1">
                {analysis.services.map((service) => (
                  <li key={service.name} className="flex items-baseline gap-2 text-[13px]" data-testid={`service-${service.name}`}>
                    <span className="font-mono text-[12.5px] font-medium text-[var(--ink)]">{service.name}</span>
                    <span className="text-[var(--ink-2)]">{roleText(service, service.role === 'web' ? analysis.webPort?.container : undefined)}</span>
                  </li>
                ))}
              </ul>
            </Section>
          ) : null}

          {analysis.webPort ? (
            <Section title="Open at">
              <p className="text-[13px] text-[var(--ink)]">
                {form ? 'The app' : analysis.webPort.service} answers on port {analysis.webPort.container}
                {analysis.webPort.published ? `, published on the server’s port ${analysis.webPort.published}` : ''}.
              </p>
              <p className="text-[12.5px] text-[var(--ink-2)]">{form ? 'Yard puts this port behind a name on your network once the app runs.' : analysis.webPort.source === 'label' ? 'Set by the yard.web-port label.' : 'Yard’s best guess; a yard.web-port label in the file settles it.'}</p>
            </Section>
          ) : null}

          {folders.length > 0 || analysis.volumes.length > 0 ? (
            <Section title="Data">
              <ul className="flex flex-col gap-1">
                {folders.map((folder) => (
                  <li key={folder.path} className="flex items-start gap-2 text-[13px]">
                    <Folder className="mt-0.5 h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-mono text-[12.5px] text-[var(--ink)]" title={folder.path}>
                        {folder.path}
                      </span>
                      <span className="block text-[12.5px] text-[var(--ink-2)]">
                        {folder.targets.join(', ')} · {folder.create ? 'Yard creates this folder' : folder.exists ? 'exists' : folder.kind === 'file' ? 'a file' : 'Docker creates it on start'}
                      </span>
                      {disks && placementLine(folder.path, disks, map, formatBytes) ? (
                        <span className="block text-[12.5px] text-[var(--ink-2)]" data-testid="folder-placement">
                          {placementLine(folder.path, disks, map, formatBytes)}
                        </span>
                      ) : null}
                    </span>
                  </li>
                ))}
                {analysis.volumes.map((volume) => (
                  <li key={volume} className="flex items-center gap-2 text-[13px]">
                    <Database className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
                    <span className="font-mono text-[12.5px] text-[var(--ink)]">{volume}</span>
                    <span className="text-[12.5px] text-[var(--ink-2)]">Docker volume</span>
                  </li>
                ))}
              </ul>
            </Section>
          ) : null}

          {missing.length > 0 ? (
            <Section title="Needs a value">
              <ul className="flex flex-col gap-2">
                {missing.map((variable) => (
                  <Variable key={variable.name} variable={variable} edit={edits[variable.name]} held={base.some((e) => e.name === variable.name && (e.masked || e.value !== ''))} onEdit={onEdit} />
                ))}
              </ul>
              <p className="text-[12.5px] text-[var(--ink-2)]">Secrets are stored sealed in Yard and written to a private .env next to the compose file.</p>
            </Section>
          ) : null}

          {analysis.warnings.length > 0 ? (
            <Section title="Worth a look">
              <ul className="flex flex-col gap-1.5">
                {analysis.warnings.map((issue, i) => (
                  <Issue key={`${issue.code}-${i}`} issue={issue} tone="warn" onReveal={form ? undefined : onReveal} form={form} />
                ))}
              </ul>
            </Section>
          ) : analysis.valid ? (
            <p className="flex items-center gap-2 text-[13px] text-[var(--ink-2)]">
              <Check className="h-4 w-4" aria-hidden="true" />
              Nothing to look at.
            </p>
          ) : null}
        </>
      )}
    </Card>
  );
}
