/**
 * @file DisksStep.tsx
 * @description Wizard step 3: per disk, keep its files and mount it, format it, use it for backups, or leave it alone; each disk kept or formatted as data (and the system disk) with its Apps and Files switches, starting at Yard's suggestion, then where apps keep their files: the Files disk with the most free space, and a short choice only when several disks are for files. The system disk's use changes after setup through the use endpoint. It talks to the disks API only through `disksClient()`; while the server has none (the client answers null) the step says disks are set up on the Storage page and stays skippable. Formatting a disk that holds files needs the word "erase" typed, and nothing is sent before the person presses Continue.
 * Used by: SetupWizard.
 */
import { useEffect, useMemo, useState } from 'react';
import { Link } from '@tanstack/react-router';
import { disksClient, requestErrorMessage, type ApplyOptions, type DiskChoice, type DiskPurpose, type SetupDisk } from '@/api';
import { useWizardStore } from '@/stores/wizardStore';
import { FormError } from '@frameer/shell/AuthShell';
import { HardDrive, Lock } from '@/icons/chrome';
import { INPUT_CLASS, SelectField, TextField } from '@/ui/fields';
import { UseToggles } from '@/ui/UseToggles';
import { StepActions, StepFrame } from './StepFrame';
import { releaseLine, releaseSentence } from '@/lib/releaseText';
import { diskPlan, filesDisks, hasRelease, systemStartingUse, type DiskPlan } from './disksPlan';

const CHOICE_LABEL: Record<DiskChoice, string> = {
  keep: 'Keep files and use it',
  format: 'Erase and use it',
  backup: 'Use for backups',
  ignore: 'Leave alone',
};

/** A disk's name (its own, or the friendly one from disksApi), the same everywhere. */
const nameOf = (d: SetupDisk) => (d.system && d.name === 'system' ? 'System disk' : d.name);

export function DisksStep({ onDone, onSkip }: { onDone: () => void; onSkip: () => void }) {
  const mark = useWizardStore((s) => s.mark);
  const [disks, setDisks] = useState<SetupDisk[] | null | undefined>(undefined);
  const [plans, setPlans] = useState<Record<string, DiskPlan>>({});
  const [dataDisk, setDataDisk] = useState('');
  const [systemUse, setSystemUse] = useState<Record<string, DiskPurpose[]>>({});
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    disksClient()
      .list()
      .then((list) => {
        if (!live) return;
        setDisks(list);
        const usable = (list ?? []).filter((d) => !d.system);
        setPlans(Object.fromEntries(usable.map((d) => [d.id, diskPlan(d)])));
      })
      .catch((reason: unknown) => {
        if (!live) return;
        setDisks(null);
        setError(requestErrorMessage(reason, 'Yard could not read the disks.'));
      });
    return () => {
      live = false;
    };
  }, []);

  const usable = useMemo(() => (disks ?? []).filter((d) => !d.system), [disks]);
  const systemDisks = (disks ?? []).filter((d) => d.system);
  const holders = usable.filter((d) => plans[d.id]?.choice === 'keep' || plans[d.id]?.choice === 'format');

  const candidates = filesDisks(holders, plans);

  const setPlan = (id: string, patch: Partial<DiskPlan>) => setPlans((current) => ({ ...current, [id]: { ...(current[id] as DiskPlan), ...patch } }));

  const blocked = usable.find((d) => plans[d.id]?.choice === 'format' && plans[d.id]?.confirm !== 'erase');

  const apply = async () => {
    setBusy(true);
    setError(null);
    const client = disksClient();
    try {
      for (const disk of usable) {
        const plan = plans[disk.id];
        if (!plan || plan.choice === 'ignore') continue;
        const kept = plan.choice === 'keep' || plan.choice === 'format';
        const options: ApplyOptions = { ...(plan.choice === 'format' ? { fs: plan.fs, ...(disk.hasData ? { confirm: plan.confirm } : {}) } : {}), ...(kept ? { use: plan.use } : {}) };
        await client.apply(disk.id, plan.choice, options);
      }
      // The system disk is already set up: what it is for changes through the use endpoint, after the rest.
      for (const disk of systemDisks) {
        const use = systemUse[disk.id] ?? systemStartingUse(disk, plans);
        if (use.length !== disk.use.length || use.some((u) => !disk.use.includes(u))) await client.setUse(disk.id, use);
      }
      // The Files disk with the most free space; with several, the person's pick. Nothing is recorded on it: the pick only
      // tells the apps step where apps keep their files.
      const target = candidates.some((d) => d.id === dataDisk) ? dataDisk : candidates[0]?.id;
      useWizardStore.getState().setFilesDisk(target || null);
      await mark('disks', 'done');
      onDone();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not set up the disks.'));
    } finally {
      setBusy(false);
    }
  };

  if (disks === undefined) {
    return (
      <StepFrame title="Your disks" intro="Yard is reading the disks in this server.">
        <p role="status" className="text-[13.5px] text-[var(--ink-2)]">
          Reading disks…
        </p>
      </StepFrame>
    );
  }

  if (disks === null || usable.length === 0) {
    return (
      <StepFrame title="Your disks" intro="Choose what happens to each disk and where apps keep their files.">
        <FormError message={error} />
        <p className="text-[13.5px] text-[var(--ink)]" data-testid="disks-unavailable">
          {disks === null ? 'Disks are set up on the Storage page.' : 'There are no other disks to set up. Yard uses the system disk for app data and files.'}{' '}
          <Link to="/storage" className="text-[var(--coral-ink)] underline">
            Open Storage
          </Link>
        </p>
        <StepActions onSkip={onSkip} onContinue={() => (disks === null ? onSkip() : void mark('disks', 'done').then(onDone))} />
      </StepFrame>
    );
  }

  const selected = candidates.some((d) => d.id === dataDisk) ? dataDisk : (candidates[0]?.id ?? '');
  const erasing = usable.filter((d) => plans[d.id]?.choice === 'format');

  return (
    <StepFrame title="Your disks" intro={`Yard found ${(disks ?? []).length}. Nothing gets erased unless you say so, per disk.`}>
      <FormError message={error} />
      <ul className="flex flex-col gap-2.5">
        {systemDisks.map((disk) => (
          <li key={disk.id} className="flex flex-wrap items-center gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] p-3.5">
            <HardDrive className="h-5 w-5 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
            <span className="min-w-0 flex-[1_1_220px]">
              <b className="text-sm font-[550] text-[var(--ink)]">
                <span>{nameOf(disk)}</span>
              </b>
              <span className="block text-[12.5px] text-[var(--ink-2)]">The operating system is installed here.{disk.useHint ? ` ${disk.useHint}` : ''}</span>
            </span>
            <UseToggles use={systemUse[disk.id] ?? systemStartingUse(disk, plans)} system label={`What ${nameOf(disk)} is for`} onChange={(use) => setSystemUse((current) => ({ ...current, [disk.id]: use }))} />
            <span className="flex items-center gap-1.5 text-[12.5px] text-[var(--ink-2)]">
              <Lock className="h-3.5 w-3.5" aria-hidden="true" />
              System disk
            </span>
          </li>
        ))}
        {usable.map((disk) => {
          const plan = plans[disk.id];
          if (!plan) return null;
          const on = plan.choice === 'keep' || plan.choice === 'format';
          return (
            <li key={disk.id} className={`flex flex-wrap items-center gap-3 rounded-[var(--radius-list)] border p-3.5 ${on ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)]'}`}>
              <HardDrive className={`h-5 w-5 flex-shrink-0 ${on ? 'text-[var(--coral-ink)]' : 'text-[var(--ink-2)]'}`} aria-hidden="true" />
              <span className="min-w-0 flex-[1_1_220px]">
                <b className="text-sm font-[550] text-[var(--ink)]">
                  <span>{nameOf(disk)}</span>
                </b>
                <span className="block text-[12.5px] text-[var(--ink-2)]">{disk.release?.blocker ? disk.release.blocker : disk.release && hasRelease(disk) ? releaseLine(disk.release) : disk.hasData ? `${disk.fs || 'Unknown format'} with files.` : `${disk.fs ? `${disk.fs}, empty.` : 'Empty.'} It stays untouched until you choose “Erase and use it”.`}{disk.useHint ? ` ${disk.useHint}` : ''}</span>
              </span>
              {on ? <UseToggles use={plan.use} label={`What ${nameOf(disk)} is for`} onChange={(use) => setPlan(disk.id, { use })} /> : null}
              <select aria-label="What to do" value={plan.choice} onChange={(e) => setPlan(disk.id, { choice: e.target.value as DiskChoice })} className={`${INPUT_CLASS} w-auto min-w-[210px]`}>
                {(Object.keys(CHOICE_LABEL) as DiskChoice[])
                  .filter((choice) => (choice !== 'keep' || (disk.hasData && !disk.release)) && (choice !== 'backup' || !disk.release) && (choice !== 'format' || !disk.release?.blocker))
                  .map((choice) => (
                    <option key={choice} value={choice}>
                      {CHOICE_LABEL[choice]}
                    </option>
                  ))}
              </select>
              {plan.choice === 'format' ? (
                <div className="flex w-full flex-col gap-3">
                  <TextField
                    label="Type erase to confirm"
                    value={plan.confirm}
                    onChange={(e) => setPlan(disk.id, { confirm: e.target.value.trim().toLowerCase() })}
                    help={disk.release && hasRelease(disk) ? releaseSentence(disk.release) : disk.hasData ? `This erases the files on ${nameOf(disk)}.` : `This sets up ${nameOf(disk)} from scratch.`}
                    autoComplete="off"
                    spellCheck={false}
                    className="max-w-[320px]"
                  />
                  <details className="text-[13px]">
                    <summary className="cursor-pointer rounded-md py-1 font-medium text-[var(--ink-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">Advanced</summary>
                    <div className="mt-2 max-w-[320px]">
                      <SelectField label="File system" value={plan.fs} onChange={(e) => setPlan(disk.id, { fs: e.target.value as 'ext4' | 'xfs' })}>
                        <option value="ext4">ext4 (default)</option>
                        <option value="xfs">XFS</option>
                      </SelectField>
                    </div>
                  </details>
                </div>
              ) : null}
            </li>
          );
        })}
      </ul>
      {candidates.length > 1 ? (
        <div className="flex max-w-[460px] flex-col gap-1.5">
          <span id="data-disk-label" className="text-[12.5px] font-medium text-[var(--ink-2)]">
            Keep app files on
          </span>
          <div role="group" aria-labelledby="data-disk-label" className="flex flex-wrap gap-1.5">
            {candidates.map((disk) => (
              <button
                key={disk.id}
                type="button"
                aria-pressed={selected === disk.id}
                onClick={() => setDataDisk(disk.id)}
                className={`rounded-[var(--radius-tree)] border px-3 py-1.5 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${selected === disk.id ? 'border-[var(--coral-line)] bg-[var(--coral-soft)] text-[var(--ink)]' : 'border-[var(--line)] text-[var(--ink-2)]'}`}
              >
                {nameOf(disk)}
              </button>
            ))}
          </div>
          <span className="text-[12.5px] text-[var(--ink-2)]">Several disks are for files, so choose one. New apps keep their files here. You can change it later on the Storage page.</span>
        </div>
      ) : null}
      {erasing.length > 0 ? (
        <div className="flex max-w-[640px] flex-col gap-1 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] px-3.5 py-3" role="note">
          <b className="text-[13.5px] font-semibold text-[var(--ink)]">{erasing.length === 1 ? `${(erasing[0] ? nameOf(erasing[0]) : '')} will be erased` : `${erasing.length} disks will be erased`}</b>
          <span className="text-[13px] text-[var(--ink)]">Type erase above to confirm, or choose Leave alone.</span>
        </div>
      ) : null}
      <StepActions onSkip={onSkip} onContinue={() => void apply()} busy={busy} busyLabel="Setting up…" disabled={Boolean(blocked)} />
    </StepFrame>
  );
}
