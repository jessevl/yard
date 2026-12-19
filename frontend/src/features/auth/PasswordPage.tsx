/**
 * @file PasswordPage.tsx
 * @description The minimal page where anyone with an account changes their own password, at /password, with no Yard session: name, current password, new password twice and, for admins, the code from the authenticator. The new password opens the shares and Yard together. The server only answers from the home network or the tailnet and limits attempts; its words are shown as they came.
 * Used by: the root layout (signed out) and the /password route.
 */
import { useState, type FormEvent } from 'react';
import { changeOwnPassword, requestErrorMessage } from '@/api';
import { FormError } from '@frameer/shell/AuthShell';
import { Field, Submit } from '@/ui/AuthFields';
import { YardAuthShell } from './YardAuthShell';
import { normalizeCode } from '@/lib/setupValidation';

export function PasswordPage() {
  const [name, setName] = useState('');
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [again, setAgain] = useState('');
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState(false);

  const mismatch = again !== '' && again !== next ? 'The two new passwords are different.' : '';
  const short = next !== '' && next.length < 10 ? 'Use at least 10 characters.' : '';

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (mismatch || short) return;
    setBusy(true);
    setError(null);
    try {
      await changeOwnPassword({ name: name.trim(), currentPassword: current, newPassword: next, code });
      setDone(true);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard did not answer. Check that you are on the home network, then try again.'));
      setCode('');
    } finally {
      setBusy(false);
    }
  };

  if (done) {
    return (
      <YardAuthShell title="Password changed">
        <p role="status" className="text-[13.5px] text-[var(--ink-2)]">
          Password changed. Use the new password to open the shares. Devices that saved the old one will ask for it again.
        </p>
      </YardAuthShell>
    );
  }

  return (
    <YardAuthShell clearTabBar title="Change your password" subtitle={`For ${window.location.hostname}. It works from the home network and the tailnet.`}>
      <form onSubmit={(event) => void submit(event)} className="flex flex-col gap-4" aria-label="Change your password">
        <FormError message={error} />
        <Field label="Name" value={name} onChange={(e) => setName(e.target.value)} autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} required autoFocus />
        <Field label="Current password" type="password" value={current} onChange={(e) => setCurrent(e.target.value)} autoComplete="current-password" required />
        <Field label="New password" type="password" value={next} error={short} help="At least 10 characters." onChange={(e) => setNext(e.target.value)} autoComplete="new-password" required />
        <Field label="New password again" type="password" value={again} error={mismatch} onChange={(e) => setAgain(e.target.value)} autoComplete="new-password" required />
        <Field
          label="Code from your authenticator app"
          help="Only admins have one. Leave it empty if you don’t."
          value={code}
          onChange={(e) => setCode(normalizeCode(e.target.value))}
          autoComplete="one-time-code"
          inputMode="numeric"
          pattern="[0-9]{6}"
          placeholder="123456"
        />
        <Submit busy={busy} busyLabel="Changing…">
          Change password
        </Submit>
      </form>
    </YardAuthShell>
  );
}
