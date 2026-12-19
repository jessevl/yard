/**
 * @file MediaSignIn.tsx
 * @description "Sign-in" in a media app's panel: Reset password (a dialog with one typed password, then the job in words; the value is cleared the moment it is sent and never read back), Show API key (the key comes only when asked, shows with a Copy button and hides again after a short while or on Hide) and Make a new key (a confirmation, then a job that also updates every app using the key). The panel holds the key only in this component's state.
 * Used by: MediaSections.
 */
import { useEffect, useState, type FormEvent } from 'react';
import { requestErrorMessage, resetMediaPassword, revealMediaKey, rotateMediaKey, type MediaApp } from '@/api';
import { Check, Copy, KeyRound, Lock } from '@/icons/chrome';
import { passwordHelp, PASSWORD_MIN } from '@/lib/mediaText';
import { useJob } from '@/lib/useJob';
import { useMediaStore } from '@/stores/mediaStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, Property } from '@/ui/Property';
import { JobSummary } from '../JobSummary';

/** How long a shown key stays on screen. */
const KEY_SHOWN_MS = 30_000;

function ResetDialog({ id, name, onClose }: { id: string; name: string; onClose: () => void }) {
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [jobId, setJobId] = useState<string | null>(null);
  const { job } = useJob(jobId);
  const running = jobId !== null && (job === undefined || job.status === 'queued' || job.status === 'running');
  const problem = password.length < PASSWORD_MIN ? `Use at least ${PASSWORD_MIN} characters.` : null;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (problem || busy) return;
    setBusy(true);
    setError(null);
    try {
      const started = await resetMediaPassword(id, password);
      setPassword('');
      setJobId(started);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not reset the password.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={`Reset the ${name} password`}
      onClose={onClose}
      footer={
        jobId ? (
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            {running ? 'Close' : 'Done'}
          </button>
        ) : (
          <>
            <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
              Cancel
            </button>
            <button type="submit" form={`media-reset-${id}`} className={CORAL_BUTTON} disabled={problem !== null || busy}>
              {busy ? 'Starting…' : 'Reset password'}
            </button>
          </>
        )
      }
    >
      {jobId ? (
        <JobSummary job={job} doing={`Setting the new password in ${name}`} />
      ) : (
        <form id={`media-reset-${id}`} onSubmit={(e) => void submit(e)} className="flex flex-col gap-3" autoComplete="off">
          <p className="text-[13px] text-[var(--ink-2)]">You type the new password once. Yard sets it in {name} and does not keep it, log it or show it.</p>
          <TextField label="New password" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} help={passwordHelp} data-autofocus />
          <ErrorLine message={error} />
        </form>
      )}
    </Dialog>
  );
}

function Key({ id, app }: { id: string; app: MediaApp | undefined }) {
  const [key, setKey] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const [asking, setAsking] = useState(false);
  const [rotateJob, setRotateJob] = useState<string | null>(null);
  const { job } = useJob(rotateJob);

  useEffect(() => {
    if (key === null) return;
    const timer = setTimeout(() => setKey(null), KEY_SHOWN_MS);
    return () => clearTimeout(timer);
  }, [key]);
  const ended = job?.status === 'succeeded';
  useEffect(() => {
    if (ended) void useMediaStore.getState().loadApp(id);
  }, [ended, id]);

  const show = async () => {
    setError(null);
    try {
      setKey(await revealMediaKey(id));
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not read the key.'));
    }
  };
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(key ?? '');
      setCopied(true);
    } catch {
      setError('Your browser did not let Yard copy it. Select the key and copy it by hand.');
    }
  };
  const hide = () => {
    setKey(null);
    setCopied(false);
  };

  return (
    <>
      <Property icon={KeyRound} label="API key">
        {key === null ? (
          <>
            <span className="font-mono text-[12px] text-[var(--ink-2)]" data-testid="media-key-masked">
              {app?.apiKey ?? ''}
            </span>
            <button type="button" className={OUTLINE_BUTTON} aria-label="Show API key" onClick={() => void show()}>
              Show
            </button>
          </>
        ) : (
          <button type="button" className={OUTLINE_BUTTON} aria-label="Hide API key" onClick={hide}>
            Hide
          </button>
        )}
      </Property>
      {key !== null ? (
        <div className="flex flex-wrap items-center gap-2 rounded-[13px] border border-[var(--line)] bg-[var(--paper)] px-3 py-2">
          <code className="min-w-0 flex-1 select-all break-all font-mono text-[12px] text-[var(--ink)]" data-testid="media-key">
            {key}
          </code>
          <button type="button" className={OUTLINE_BUTTON} aria-label="Copy API key" onClick={() => void copy()}>
            {copied ? <Check className="h-3.5 w-3.5" aria-hidden="true" /> : <Copy className="h-3.5 w-3.5" aria-hidden="true" />}
            {copied ? 'Copied' : 'Copy'}
          </button>
        </div>
      ) : null}
      <div>
        <button type="button" className={OUTLINE_BUTTON} disabled={rotateJob !== null && job?.status !== 'failed' && job?.status !== 'succeeded'} onClick={() => setAsking(true)}>
          Make a new key
        </button>
      </div>
      {rotateJob ? <JobSummary job={job} doing="Making a new key" /> : null}
      <ErrorLine message={error} />
      {asking ? (
        <ConfirmDialog
          title="Make a new API key?"
          actionLabel="Make a new key"
          onClose={() => setAsking(false)}
          onConfirm={async () => {
            try {
              setRotateJob(await rotateMediaKey(id));
              hide();
              return null;
            } catch (reason) {
              return requestErrorMessage(reason, 'Yard could not make a new key.');
            }
          }}
        >
          <p>The old key stops working. Yard puts the new one into every app that uses it. Phone apps and scripts that have the old key need the new one.</p>
        </ConfirmDialog>
      ) : null}
    </>
  );
}

export function MediaSignIn({ id, name, app }: { id: string; name: string; app: MediaApp | undefined }) {
  const [resetting, setResetting] = useState(false);
  return (
    <>
      <Property icon={Lock} label="Password">
        <button type="button" className={OUTLINE_BUTTON} aria-label="Reset password" onClick={() => setResetting(true)}>
          Reset
        </button>
      </Property>
      <Key id={id} app={app} />
      <PanelNote>{app?.user ? `Signed in as ${app.user}. ` : ''}Yard keeps the key sealed and shows it only when you ask.</PanelNote>
      {resetting ? <ResetDialog id={id} name={name} onClose={() => setResetting(false)} /> : null}
    </>
  );
}
