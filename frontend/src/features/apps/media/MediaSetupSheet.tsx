/**
 * @file MediaSetupSheet.tsx
 * @description The media setup as three steps: Which apps (the chosen ones), Where (Files: the disk for downloads and the library as radio cards with free space, one disk once media apps exist, warned when small or the same as App data; App data: where the settings go), and a Summary of both choices before "Set up" and Sign-in (one user name and password for the apps that have their own, at least 10 characters, with the note that the apps are reachable at home and nothing is public). "Set up" sends the chosen disk with the request and starts the jobs through the media store; the sheet closes and the password is held only in this sheet's state and is gone with it.
 * Used by: MediaGroup.
 */
import { useEffect, useState, type FormEvent } from 'react';
import { type PrebuiltEntry } from '@/api';
import { MediaMark } from '@/icons/MediaMark';
import { Globe } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useStorageMap } from '@/lib/useStorageMap';
import { mediaName, passwordHelp, PASSWORD_MIN } from '@/lib/mediaText';
import { useHomeDomainStore } from '@/stores/homeDomainStore';
import { useMediaStore } from '@/stores/mediaStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { Step, Steps } from '@frameer/components/ui/Steps';
import { existingTreeDisk, initialDisk, mediaChoices, suggestedDisk } from './mediaDisks';
import { MediaWhereStep } from './MediaWhereStep';

const FORM_ID = 'media-setup';

interface Props {
  /** The apps being set up, ticked. */
  apps: string[];
  entries: PrebuiltEntry[];
  onClose: () => void;
}

export function MediaSetupSheet({ apps, entries, onClose }: Props) {
  const { map } = useStorageMap();
  const [picked, setPicked] = useState<string | null>(null);
  const [user, setUser] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The apps' names: <id>.<home domain> while one is set, else <id>.local.
  const homeDomain = useHomeDomainStore((s) => (s.status?.configured ? s.status.domain : ''));
  useEffect(() => {
    const store = useHomeDomainStore.getState();
    if (!store.status) void store.refresh();
  }, []);

  const count = `${apps.length} ${apps.length === 1 ? 'app' : 'apps'}`;
  const names = apps.map(mediaName);
  const signInProblem = user.trim() === '' ? 'Type a user name.' : password.length < PASSWORD_MIN ? `Use at least ${PASSWORD_MIN} characters for the password.` : null;

  // Once media apps exist their tree has a disk and only that one can be chosen; before, the disk Yard would pick today is preselected.
  const existing = existingTreeDisk(entries);
  const choices = mediaChoices(map, existing);
  const selected = picked ?? initialDisk(choices, existing, suggestedDisk(entries, apps));
  // Without a map Yard cannot list disks; the request then carries no disk and the server picks, as it always did.
  const diskProblem = choices.length > 0 && selected === '' ? 'No disk is set up for files.' : null;
  const appState = entries.find((e) => apps.includes(e.id))?.placement.state;
  const stateName = appState?.name ?? 'the system disk';
  const appDisk = map?.disks.find((d) => d.serial === appState?.serial);
  const chosenDisk = choices.find((c) => c.disk.serial === selected)?.disk;

  const start = async (event: FormEvent) => {
    event.preventDefault();
    if (signInProblem || diskProblem) return;
    setBusy(true);
    setError(null);
    const problem = await useMediaStore.getState().setup({ apps, user: user.trim(), password, ...(selected ? { filesDisk: selected } : {}) });
    if (problem) {
      setError(problem);
      setBusy(false);
      return;
    }
    // The sheet unmounts and takes the password with it.
    onClose();
  };

  return (
    <Dialog
      title={`Set up ${count}`}
      onClose={onClose}
      size="xl"
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form={FORM_ID} className={CORAL_BUTTON} disabled={busy || signInProblem !== null || diskProblem !== null} aria-busy={busy}>
            {busy ? 'Starting…' : 'Set up'}
          </button>
        </>
      }
    >
      <form id={FORM_ID} onSubmit={(event) => void start(event)} aria-label="Media setup" autoComplete="off" className="flex flex-col gap-4">
        <p className="text-[13px] text-[var(--ink-2)]">Nothing is set up until you press Set up.</p>
        <Steps label="Media setup steps">
          <Step state="done" title="Which apps">
            <div className="flex flex-wrap gap-2" aria-label="Apps to set up" role="group">
              {apps.map((id) => (
                <MediaMark key={id} id={id} size={28} />
              ))}
            </div>
            <Facts>
              <Fact label="Apps">{names.join(', ')}</Fact>
            </Facts>
          </Step>
          <Step state={diskProblem ? 'current' : 'done'} title="Where">
            <MediaWhereStep choices={choices} selected={selected} onPick={setPicked} appDisk={appDisk} stateName={stateName} />
          </Step>
          <Step state={signInProblem ? 'current' : 'done'} title="Sign-in">
            <p className="text-[13px] text-[var(--ink-2)]">{names.join(', ')} {names.length === 1 ? 'gets' : 'each get'} this user name and password. Yard does not keep the password.</p>
            <TextField label="User name" value={user} onChange={(e) => setUser(e.target.value)} autoComplete="username" />
            <TextField label="Password" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" help={passwordHelp} />
            <p className="flex items-start gap-2.5 rounded-[var(--radius-list)] bg-[var(--paper-2)] px-3 py-2.5 text-[13px] text-[var(--ink)]">
              <Globe className="mt-0.5 h-[18px] w-[18px] flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
              <span>
                Reachable at <code className="font-mono text-[12.5px]">{apps[0] ?? 'app'}.{homeDomain || 'local'}</code> and so on. Nothing is public.
              </span>
            </p>
          </Step>
          <Step state="done" title="Summary">
            <Facts>
              <Fact label="Files">{chosenDisk ? `${chosenDisk.name}, ${formatBytes(chosenDisk.free)} free: media-stack folder with downloads and the library` : 'The disk Yard picks'}</Fact>
              <Fact label="App data">{`${appDisk?.name ?? stateName}: each app's settings, under the apps folder`}</Fact>
              <Fact label="Backed up">Settings only; not the files</Fact>
            </Facts>
          </Step>
        </Steps>
        <ErrorLine message={error} />
      </form>
    </Dialog>
  );
}
