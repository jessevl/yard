/**
 * @file AccountRows.tsx
 * @description The rows of Your account that open in place to more than one field, on Frameer's settings kit: the password (the current one, the new one twice, "Change password"), and two-step sign-in (for an admin a fact; for a member Turn on, which shows the key as a QR code and asks for its code, or Turn off, which asks for the password and a code). Typed text not saved asks before the page is left.
 * Used by: AccountPage.
 */
import { useState, type FormEvent, type ReactNode } from 'react';
import { DANGER_BUTTON, Row, SAVE_BUTTON } from '@frameer/settings';
import { confirmTwoStep, patchAccount, requestErrorMessage, startTwoStep, stopTwoStep, type Account, type Authenticator } from '@/api';
import { passwordProblem } from '@/features/people/peopleText';
import { normalizeCode } from '@/lib/setupValidation';
import { TotpQr } from '@/ui/TotpQr';
import { useUnsavedText } from '@/ui/settings/unsaved';
import { Field } from '@/ui/settings/Field';

function Problem({ message }: { message: string | null }) {
  if (!message) return null;
  return (
    <p role="alert" className="text-[12.5px] text-[var(--hue-red-ink)]">
      {message}
    </p>
  );
}

function Actions({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap justify-end gap-2">{children}</div>;
}

export function PasswordRow({ onSaved }: { onSaved: (a: Account) => void }) {
  const [open, setOpen] = useState(false);
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [again, setAgain] = useState('');
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const nextError = next ? passwordProblem(next) : '';
  const mismatch = again !== '' && again !== next ? 'The two passwords are not the same.' : null;
  const ready = current !== '' && next !== '' && !nextError && again === next;
  useUnsavedText('account-password', open && (current !== '' || next !== '' || again !== ''));

  const reset = () => {
    setCurrent('');
    setNext('');
    setAgain('');
    setError(null);
  };
  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (!ready) return;
    setBusy(true);
    setError(null);
    try {
      onSaved(await patchAccount({ currentPassword: current, newPassword: next }));
      reset();
      setOpen(false);
      setDone(true);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not change your password.'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Row
      line="lock"
      label="Password"
      hint="Also opens your shares."
      value={done ? 'Changed' : undefined}
      open={open}
      onOpenChange={(value) => {
        setOpen(value);
        if (value) setDone(false);
        else reset();
      }}
      testId="row-password"
    >
      <form className="flex flex-col gap-3" onSubmit={(event) => void save(event)} aria-label="Change your password">
        <Field label="Current password" type="password" autoComplete="current-password" value={current} onChange={setCurrent} />
        <Field label="New password" type="password" autoComplete="new-password" value={next} error={nextError || null} help="At least 10 characters." onChange={setNext} />
        <Field label="New password again" type="password" autoComplete="new-password" value={again} error={mismatch} onChange={setAgain} />
        <Problem message={error} />
        <Actions>
          <button type="submit" className={SAVE_BUTTON} disabled={busy || !ready}>
            {busy ? 'Changing…' : 'Change password'}
          </button>
        </Actions>
      </form>
    </Row>
  );
}

export function TwoStepRow({ account, onChanged }: { account: Account; onChanged: (a: Account) => void }) {
  const [open, setOpen] = useState(false);
  const [setup, setSetup] = useState<Authenticator | null>(null);
  const [code, setCode] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const admin = account.role === 'admin';
  useUnsavedText('account-two-step', open && (code !== '' || password !== ''));

  const run = async (action: () => Promise<void>, fallback: string) => {
    setBusy(true);
    setError(null);
    try {
      await action();
      setOpen(false);
    } catch (reason) {
      setError(requestErrorMessage(reason, fallback));
    } finally {
      setBusy(false);
    }
  };
  const close = (value: boolean) => {
    setOpen(value);
    setCode('');
    setPassword('');
    setError(null);
    if (!value) setSetup(null);
  };

  if (admin) {
    return <Row line="shield" label="Two-step sign-in" hint={<span className="whitespace-normal">Admins always sign in with a code from an authenticator app. Another admin can make a new key if you lose your phone.</span>} value="On" testId="row-two-step" />;
  }
  return (
    <Row line="shield" label="Two-step sign-in" hint={account.twoStep ? 'You sign in with your password and a code.' : 'Optional for members.'} value={account.twoStep ? 'On' : 'Off'} open={open} onOpenChange={close} testId="row-two-step">
      {account.twoStep ? (
        <form
          className="flex flex-col gap-3"
          aria-label="Turn off two-step sign-in"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => onChanged(await stopTwoStep(password, code)), 'Yard could not turn two-step sign-in off.');
          }}
        >
          <Field label="Confirm with your password" type="password" autoComplete="current-password" value={password} onChange={setPassword} />
          <Field label="Code from your app" inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(value) => setCode(normalizeCode(value))} />
          <Problem message={error} />
          <Actions>
            <button type="submit" className={DANGER_BUTTON} disabled={busy || !password || code.length < 6}>
              Turn off
            </button>
          </Actions>
        </form>
      ) : setup ? (
        <form
          className="flex flex-col gap-3"
          aria-label="Turn on two-step sign-in"
          onSubmit={(event) => {
            event.preventDefault();
            void run(async () => {
              onChanged(await confirmTwoStep(code));
              setSetup(null);
              setCode('');
            }, 'Yard could not check that code.');
          }}
        >
          <TotpQr url={setup.otpauthUrl} secret={setup.totpSecret} />
          <Field label="Code from your app" inputMode="numeric" autoComplete="one-time-code" value={code} help="The 6 digits it shows for Yard now. Two-step is on once this matches." onChange={(value) => setCode(normalizeCode(value))} />
          <Problem message={error} />
          <Actions>
            <button type="submit" className={SAVE_BUTTON} disabled={busy || code.length < 6}>
              Turn on
            </button>
          </Actions>
        </form>
      ) : (
        <div className="flex flex-col gap-3">
          <p className="text-[13px] text-[var(--ink-2)]">Add a code from an authenticator app to your sign-in, so a stolen password isn’t enough.</p>
          <Problem message={error} />
          <Actions>
            <button
              type="button"
              className={SAVE_BUTTON}
              disabled={busy}
              onClick={() => {
                setBusy(true);
                setError(null);
                startTwoStep().then(
                  (started) => {
                    setSetup(started);
                    setBusy(false);
                  },
                  (reason: unknown) => {
                    setError(requestErrorMessage(reason, 'Yard could not start two-step sign-in.'));
                    setBusy(false);
                  },
                );
              }}
            >
              Turn on…
            </button>
          </Actions>
        </div>
      )}
    </Row>
  );
}
