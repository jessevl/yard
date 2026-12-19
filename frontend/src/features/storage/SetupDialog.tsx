/**
 * @file SetupDialog.tsx
 * @description Sets up a new disk: choose between formatting it (ext4 default, XFS option), mounting the filesystem that is already on it as it is, or keeping it where it is mounted; name it (it mounts at /mnt/<name>) and say what it is for: app data, files, both (Yard's suggestion first, with its reason) or backups. Erasing a disk that holds data needs the word "erase" typed, which lists what will be lost; the server hands out the confirmation only for that. After the request the job's steps show here.
 * Used by: the Disks screen.
 */
import { useState } from 'react';
import { requestErrorMessage, type Disk, type DiskPurpose, type SetupMode } from '@/api';
import { formatBytes } from '@/lib/format';
import { releaseSentence } from '@/lib/releaseText';
import { useJob } from '@/lib/useJob';
import { useDisksStore } from '@/stores/disksStore';
import { JobNote } from './JobNote';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { SelectField, TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { nameProblem, nextName } from './diskText';

const DANGER_BUTTON =
  'inline-flex h-8 flex-shrink-0 items-center justify-center rounded-full border px-3.5 text-[13px] font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:cursor-not-allowed disabled:opacity-60';

/** What the disk is for, as one choice: the App data and Files uses of a data disk, or backups. */
type Purpose = 'apps+files' | 'files' | 'apps' | 'backup';
const PURPOSES: readonly { value: Purpose; label: string }[] = [
  { value: 'apps+files', label: 'App data and files' },
  { value: 'files', label: 'Files' },
  { value: 'apps', label: 'App data' },
  { value: 'backup', label: 'Backups' },
];
const USES: Record<Exclude<Purpose, 'backup'>, DiskPurpose[]> = { 'apps+files': ['apps', 'files'], files: ['files'], apps: ['apps'] };

/** Yard's suggestion for the disk (SuggestUse), else backups for a USB disk and both uses for any other. */
function startingPurpose(disk: Disk): Purpose {
  const s = disk.suggestedUse;
  if (s.includes('backup') || (s.length === 0 && disk.kind === 'USB')) return 'backup';
  if (s.includes('apps') && !s.includes('files')) return 'apps';
  if (s.includes('files') && !s.includes('apps')) return 'files';
  return 'apps+files';
}

function Choice({ id, value, current, onPick, title, children, disabled }: { id: string; value: SetupMode; current: SetupMode; onPick: (m: SetupMode) => void; title: string; children: string; disabled?: boolean }) {
  return (
    <label htmlFor={id} className={`flex items-start gap-2.5 rounded-[var(--radius-tree)] border p-2.5 text-[13px] ${current === value ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)]'} ${disabled ? 'opacity-60' : ''}`}>
      <input id={id} type="radio" name="setup-mode" className="mt-0.5 h-4 w-4 accent-[var(--coral-strong)]" checked={current === value} disabled={disabled} onChange={() => onPick(value)} />
      <span className="flex flex-col gap-0.5">
        <b className="font-semibold text-[var(--ink)]">{title}</b>
        <span className="text-[12.5px] text-[var(--ink-2)]">{children}</span>
      </span>
    </label>
  );
}

export function SetupDialog({ disk, all, onClose }: { disk: Disk; all: readonly Disk[]; onClose: () => void }) {
  const usable = disk.partitions.filter((p) => p.usable);
  const mountedNow = disk.partitions.some((p) => p.mountpoints.length > 0);
  const blocker = disk.release?.blocker ?? '';
  const sentence = disk.release && disk.release.arrays.length + disk.release.groups.length > 0 && !blocker ? releaseSentence(disk.release) : '';
  const canFormat = !mountedNow && !blocker;
  const [mode, setMode] = useState<SetupMode>(disk.hasData && usable.length > 0 ? (mountedNow ? 'keep' : 'mount') : 'format');
  const [purpose, setPurpose] = useState<Purpose>(startingPurpose(disk));
  const role: 'data' | 'backup' = purpose === 'backup' ? 'backup' : 'data';
  const [name, setName] = useState(nextName(all, role === 'backup' ? 'usb' : 'data'));
  const [fs, setFs] = useState<'ext4' | 'xfs'>('ext4');
  const [partition, setPartition] = useState(usable[0]?.path ?? '');
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [jobId, setJobId] = useState<string | null>(null);
  const { job } = useJob(jobId);

  const erases = mode === 'format' && disk.hasData;
  const problem = nameProblem(name);
  const ready = !problem && (mode !== 'format' || canFormat) && (!erases || typed.trim() === 'erase') && (mode === 'format' || usable.length > 0);
  const finished = job?.status === 'succeeded';
  const failed = job?.status === 'failed' || job?.status === 'cancelled';
  const setup = useDisksStore((s) => s.setup);

  const start = async () => {
    setBusy(true);
    setError(null);
    try {
      const request = { mode, name, role, ...(purpose === 'backup' ? {} : { use: USES[purpose] }), ...(mode === 'format' ? { fs } : { partition }) };
      setJobId(await setup(disk.serial, request, typed.trim()));
    } catch (e) {
      setError(requestErrorMessage(e, 'Yard could not start the setup.'));
      setBusy(false);
    }
  };

  const label = `${disk.model || 'This disk'}, ${formatBytes(disk.size)}`;
  const footer = jobId ? (
    <button type="button" className={OUTLINE_BUTTON} data-autofocus onClick={onClose} disabled={!finished && !failed}>
      {finished ? 'Done' : 'Close'}
    </button>
  ) : (
    <>
      <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
        Cancel
      </button>
      <button
        type="button"
        className={erases ? DANGER_BUTTON : CORAL_BUTTON}
        style={erases ? { background: 'var(--hue-red-fill)', color: 'var(--hue-red-ink)', borderColor: 'var(--hue-red-ink)' } : undefined}
        disabled={!ready || busy}
        onClick={() => void start()}
      >
        {erases ? 'Erase and set up' : mode === 'format' ? 'Format and set up' : 'Set up disk'}
      </button>
    </>
  );

  return (
    <Dialog title={`Set up ${label}`} onClose={onClose} footer={footer}>
      {jobId ? (
        <div className="flex flex-col gap-3">
          <JobNote job={job} doing="Setting up the disk" />
          {job && job.status !== 'succeeded' && job.status !== 'failed' ? <progress className="h-1.5 w-full" max={100} value={job.progress} aria-label="Progress" /> : null}
          {finished ? <p className="text-[13px] text-[var(--ink-2)]">{name} is ready. Create folders on it from the Folders page.</p> : null}
        </div>
      ) : (
        <div className="flex flex-col gap-3.5">
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-[12.5px] font-medium text-[var(--ink-2)]">What to do with it</legend>
            <Choice id="mode-format" value="format" current={mode} onPick={setMode} title="Format it" disabled={!canFormat}>
              {blocker || (canFormat ? 'Erase the disk and make one new filesystem on it.' : 'It is in use, so it cannot be erased. Eject it first.')}
            </Choice>
            {usable.length > 0 && !mountedNow ? (
              <Choice id="mode-mount" value="mount" current={mode} onPick={setMode} title="Use what is on it">
                Use the files already on it, as they are, and keep it connected after a restart. Nothing is erased.
              </Choice>
            ) : null}
            {usable.length > 0 && mountedNow ? (
              <Choice id="mode-keep" value="keep" current={mode} onPick={setMode} title="Keep it where it is">
                It is already in use. Yard notes it and changes nothing on the disk.
              </Choice>
            ) : null}
          </fieldset>
          <div className="grid grid-cols-2 gap-2.5">
            <TextField
              label="Name"
              value={name}
              error={problem}
              help={`Kept at /mnt/${name || '…'}`}
              onChange={(e) => setName(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              data-autofocus
            />
            <SelectField
              label="Used for"
              value={purpose}
              help={disk.useHint || undefined}
              onChange={(e) => {
                const next = PURPOSES.find((p) => p.value === e.target.value)?.value ?? 'apps+files';
                const nextRole = next === 'backup' ? 'backup' : 'data';
                if (name === nextName(all, role === 'backup' ? 'usb' : 'data')) setName(nextName(all, nextRole === 'backup' ? 'usb' : 'data'));
                setPurpose(next);
              }}
            >
              {PURPOSES.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </SelectField>
          </div>
          {mode === 'format' ? (
            <SelectField label="Filesystem" value={fs} onChange={(e) => setFs(e.target.value === 'xfs' ? 'xfs' : 'ext4')} help="ext4 suits almost everyone. XFS copes better with very large files.">
              <option value="ext4">ext4</option>
              <option value="xfs">XFS</option>
            </SelectField>
          ) : usable.length > 1 ? (
            <SelectField label="Filesystem to use" value={partition} onChange={(e) => setPartition(e.target.value)}>
              {usable.map((p) => (
                <option key={p.path} value={p.path}>
                  {p.path} · {p.fs}
                  {p.label ? ` · ${p.label}` : ''} · {formatBytes(p.size)}
                </option>
              ))}
            </SelectField>
          ) : null}
          {erases ? (
            <div className="flex flex-col gap-2 rounded-[var(--radius-tree)] p-3 text-[13px]" style={{ background: 'var(--hue-red-fill)', color: 'var(--hue-red-ink)' }} role="alert">
              <b className="font-semibold">Everything on this disk will be erased</b>
              <span>
                {sentence ? `${sentence} ` : null}
                {sentence ? null : disk.partitions.length
                  ? `It holds ${disk.partitions.map((p) => `${p.fs}${p.label ? ` “${p.label}”` : ''} (${formatBytes(p.size)})`).join(', ')}.`
                  : 'It has a partition table.'}{' '}
                This cannot be undone.
              </span>
            </div>
          ) : null}
          {erases ? <TextField label="Type erase to confirm" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} /> : null}
          <ErrorLine message={error} />
        </div>
      )}
    </Dialog>
  );
}
