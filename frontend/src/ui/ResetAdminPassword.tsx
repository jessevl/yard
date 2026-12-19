/**
 * @file ResetAdminPassword.tsx
 * @description "Reset the admin password" for every suite app: the person types a new password twice, Yard hands it to the app through its reset variables for one restart and then removes it again. The value is sent once, never shown or read back, and cleared from the form the moment it is sent. Yard takes it out of the app's settings itself instead of offering "Clear it now" after a sign-in, because a leftover value would reset the password on every restart and sits in a file in plain text, and it cannot wait for a sign-in that may never come.
 * Used by: SuiteAppStatus.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, resetSuitePassword, type SuiteId } from '@/api';
import { Spinner } from '@frameer/components/ui/Spinner';
import { Check } from '@/icons/chrome';
import { stripStamp, useJob } from '@/lib/useJob';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';

const MIN = 8;

/** What is wrong with the two entries, or null. */
function passwordProblem(password: string, again: string): string | null {
  if (password.length < MIN) return `Use at least ${MIN} characters.`;
  if (password !== again) return 'The two passwords differ.';
  return null;
}

function Progress({ jobId, name, email, onClose }: { jobId: string; name: string; email: string; onClose: () => void }) {
  const { job } = useJob(jobId);
  const status = job?.status ?? 'queued';
  const running = status === 'queued' || status === 'running';
  return (
    <Dialog
      title={`Reset the ${name} admin password`}
      onClose={onClose}
      footer={
        running ? undefined : (
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Close
          </button>
        )
      }
    >
      <div role="status" className="flex flex-col gap-2 text-[13.5px] text-[var(--ink)]">
        {running ? (
          <span className="flex items-center gap-2">
            <Spinner size={16} />
            {job?.message ? stripStamp(job.message) : `Restarting ${name}…`}
          </span>
        ) : status === 'succeeded' ? (
          <>
            <span className="flex items-center gap-2">
              <Check className="h-4 w-4" aria-hidden="true" style={{ color: 'var(--hue-green-ink)' }} />
              {name} has the new password.
            </span>
            <span className="text-[var(--ink-2)]">
              Sign in with {email ? <b>{email}</b> : 'the admin e-mail'} and the password you just chose. Yard has already taken it out of {name}’s settings, so there is nothing to clear.
            </span>
          </>
        ) : (
          <ErrorLine message={job?.error || `The reset ${status}. Yard did not keep the password.`} />
        )}
      </div>
    </Dialog>
  );
}

export function ResetAdminPassword({ id, name, email, onClose }: { id: SuiteId; name: string; email: string; onClose: () => void }) {
  const [password, setPassword] = useState('');
  const [again, setAgain] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [jobId, setJobId] = useState<string | null>(null);
  const problem = passwordProblem(password, again);

  if (jobId) return <Progress jobId={jobId} name={name} email={email} onClose={onClose} />;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (problem || busy) return;
    setBusy(true);
    setError(null);
    try {
      const job = await resetSuitePassword(id, password);
      // Gone from the form as soon as it has been sent.
      setPassword('');
      setAgain('');
      setJobId(job);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not reset the password.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={`Reset the ${name} admin password`}
      onClose={onClose}
      footer={
        <div className="flex gap-2">
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form="reset-admin-password" className={CORAL_BUTTON} disabled={problem !== null || busy}>
            {busy ? 'Starting…' : 'Reset password'}
          </button>
        </div>
      }
    >
      <form id="reset-admin-password" onSubmit={(e) => void submit(e)} className="flex flex-col gap-3" autoComplete="off">
        <p className="text-[13px] text-[var(--ink-2)]">
          {name} cannot e-mail a reset link. Yard gives it the new password through its settings and restarts it once, then removes the password from the settings again. You enter it once; Yard seals it, never logs it and never shows it.
        </p>
        <TextField label="New password" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} data-autofocus />
        <TextField label="Type it again" type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} error={again !== '' && problem ? problem : null} />
        <ErrorLine message={error} />
      </form>
    </Dialog>
  );
}
