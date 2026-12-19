/**
 * @file RestoreFromBackup.tsx
 * @description "Restore from a Yard settings backup" in the first-run wizard: the recovery key and where the backup is, the settings restore points found there, a clear sentence about what the restore does and does not do, then Yard restarts into the restored settings. Nothing on this server changes until the person confirms the chosen restore point.
 * Used by: BackupsStep.
 */
import { useEffect, useState, type FormEvent } from 'react';
import { getHealth, type RestorePoint } from '@/api';
import { formatDateTime } from '@/lib/format';
import { emptyRecoverDraft, recoverInput, recoverProblem, type RecoverDraft, type RecoverKind } from '@/lib/recoverForm';
import { useRecoverStore } from '@/stores/recoverStore';
import { CORAL_BUTTON, OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { AzureFields } from '@/ui/AzureFields';
import { SelectField, TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { StepFrame } from './StepFrame';

const KINDS: readonly { value: RecoverKind; label: string }[] = [
  { value: 'local', label: 'Folder' },
  { value: 's3', label: 'S3' },
  { value: 'sftp', label: 'SFTP' },
  { value: 'azure', label: 'Azure' },
];

function pointLabel(p: RestorePoint): string {
  return `${formatDateTime(p.time)} · ${p.hostname || 'old server'}`;
}

export function RestoreFromBackup({ onBack }: { onBack: () => void }) {
  const [draft, setDraft] = useState<RecoverDraft>(emptyRecoverDraft);
  const [chosen, setChosen] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const { phase, points, error, canRestart } = useRecoverStore();
  const set = <K extends keyof RecoverDraft>(key: K, value: RecoverDraft[K]) => setDraft((d) => ({ ...d, [key]: value }));
  const text = (key: Exclude<keyof RecoverDraft, 'customEndpoint'>) => ({ value: draft[key], onChange: (e: { target: { value: string } }) => set(key, e.target.value) });

  useEffect(() => () => useRecoverStore.getState().reset(), []);
  // The newest restore point unless the person picked another.
  const selected = chosen || points[0]?.id || '';

  // After the restart request the server goes away for a moment; reload when it answers again, so the sign-in shows the restored accounts.
  useEffect(() => {
    if (phase !== 'restarting') return;
    const timer = window.setInterval(() => {
      getHealth()
        .then(() => window.location.reload())
        .catch(() => undefined);
    }, 3000);
    return () => window.clearInterval(timer);
  }, [phase]);

  const find = (event: FormEvent) => {
    event.preventDefault();
    const missing = recoverProblem(draft);
    setProblem(missing);
    if (!missing) void useRecoverStore.getState().find(recoverInput(draft));
  };

  if (phase === 'staged' || phase === 'restarting') {
    return (
      <StepFrame title="Restore is ready" intro="Yard restarts to switch to the settings from the backup.">
        <div className="flex max-w-[560px] flex-col gap-3 text-[13.5px] text-[var(--ink)]">
          <p>
            After the restart, sign in with a person from the old server. Their sign-ins are made again here. Everyone needs a new password set on the People page to open shares again; admins get their share sign-in back when they next sign in. Disks that are plugged in are connected again, and the others wait for their disk. Apps that are not on this server yet come back as files, ready to start.
          </p>
          <p className="text-[var(--ink-2)]">The settings of this server before the restore are kept beside the restored ones.</p>
          <ErrorLine message={error} />
          {phase === 'restarting' ? (
            <p role="status" data-testid="restarting">
              Yard is restarting. This page reloads when it is back.
            </p>
          ) : canRestart ? (
            <div>
              <button type="button" className={CORAL_BUTTON} onClick={() => void useRecoverStore.getState().restart()}>
                Restart Yard now
              </button>
            </div>
          ) : (
            <p data-testid="restart-by-hand">Yard cannot restart itself here. Restart the yard container to finish, then reload this page.</p>
          )}
        </div>
      </StepFrame>
    );
  }

  if (phase === 'points' || phase === 'staging') {
    return (
      <StepFrame title="Choose a settings backup" intro="These are the Yard settings backups found there, newest first.">
        <div className="flex max-w-[560px] flex-col gap-3">
          <SelectField label="Settings backup" value={selected} onChange={(e) => setChosen(e.target.value)}>
            {points.map((p) => (
              <option key={p.id} value={p.id}>
                {pointLabel(p)}
              </option>
            ))}
          </SelectField>
          <p className="text-[13px] text-[var(--ink-2)]">Nothing on this server changes until you restart in the next step.</p>
          <ErrorLine message={error} />
          <div className="flex items-center gap-2">
            <button type="button" className={OUTLINE_BUTTON} disabled={phase === 'staging'} onClick={() => useRecoverStore.getState().reset()}>
              Back
            </button>
            <span className="flex-1" />
            <button type="button" className={CORAL_BUTTON} disabled={phase === 'staging' || !selected} onClick={() => void useRecoverStore.getState().stage(recoverInput(draft), selected)}>
              {phase === 'staging' ? 'Preparing…' : 'Use this backup'}
            </button>
          </div>
        </div>
      </StepFrame>
    );
  }

  return (
    <StepFrame title="Restore from a Yard settings backup" intro="This brings back the settings, people, shares, routes and app definitions of another Yard server. You need its recovery key and to reach the place its backups went.">
      <form onSubmit={find} className="flex max-w-[560px] flex-col gap-3" aria-label="Find a settings backup">
        <TextField label="Recovery key" autoComplete="off" spellCheck={false} {...text('recoveryKey')} help="The 55 characters shown when backups were set up." required />
        <Segmented label="Where the backup is" options={KINDS} value={draft.kind} onChange={(kind) => set('kind', kind)} />
        {draft.kind === 'local' ? <TextField label="Folder" placeholder="/mnt/backup" spellCheck={false} {...text('path')} help="A folder on this server, for example on a USB disk that is plugged in." required /> : null}
        {draft.kind === 's3' ? (
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(200px,1fr))]">
            <TextField label="Endpoint" placeholder="https://fsn1.your-objectstorage.com" spellCheck={false} {...text('endpoint')} required />
            <TextField label="Bucket" spellCheck={false} {...text('bucket')} required />
            <TextField label="Region" spellCheck={false} {...text('region')} />
            <TextField label="Folder in the bucket" spellCheck={false} {...text('prefix')} />
            <TextField label="Access key" autoComplete="off" spellCheck={false} {...text('accessKey')} />
            <TextField label="Secret key" type="password" autoComplete="new-password" {...text('secretKey')} />
          </div>
        ) : null}
        {draft.kind === 'sftp' ? (
          <div className="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(200px,1fr))]">
            <TextField label="Server" spellCheck={false} {...text('host')} required />
            <TextField label="Port" inputMode="numeric" {...text('port')} />
            <TextField label="User name" autoComplete="off" spellCheck={false} {...text('user')} required />
            <TextField label="Folder on the server" placeholder="/backups/yard" spellCheck={false} {...text('remotePath')} required />
            <label className="flex flex-col gap-1 text-[12.5px] font-medium text-[var(--ink-2)] sm:col-span-2">
              Private key
              <textarea
                value={draft.privateKey}
                onChange={(e) => set('privateKey', e.target.value)}
                rows={4}
                spellCheck={false}
                autoComplete="off"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                className="w-full min-w-0 rounded-[var(--radius-tree)] border border-[var(--line-2)] bg-[var(--paper)] p-3 font-mono text-[12px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
              />
              <span className="font-normal">The key Yard signs in with. It is sent once and not stored.</span>
            </label>
          </div>
        ) : null}
        {draft.kind === 'azure' ? <AzureFields draft={draft} set={set} /> : null}
        <ErrorLine message={problem ?? error} />
        <div className="flex items-center gap-2">
          <button type="button" className={OUTLINE_BUTTON} onClick={onBack} disabled={phase === 'finding'}>
            Back
          </button>
          <span className="flex-1" />
          <button type="submit" className={CORAL_BUTTON} disabled={phase === 'finding'} aria-busy={phase === 'finding'}>
            {phase === 'finding' ? 'Looking…' : 'Find settings backups'}
          </button>
        </div>
      </form>
    </StepFrame>
  );
}
