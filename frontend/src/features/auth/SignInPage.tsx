/**
 * @file SignInPage.tsx
 * @description Sign-in: name or e-mail, password and, when the account has two-step on (admins always do), the 6-digit code from the authenticator app, then "Keep me signed in" (unchecked, the session ends when the tab or window closes), in the suite's shared sign-in layout. The server's answer is shown as it comes: one message for any wrong part (it never says which), and its rate limit.
 * Used by: the root layout when nobody is signed in.
 */
import { useState, type FormEvent } from 'react';
import { caCertificateUrl, needsCode, requestErrorMessage, setKeepSignedIn } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { FormError } from '@frameer/shell/AuthShell';
import { AuthHint, KeepSignedIn } from '@frameer/shell/AuthParts';
import { Field, Submit } from '@/ui/AuthFields';
import { YardAuthShell } from './YardAuthShell';
import { normalizeCode } from '@/lib/setupValidation';

/** On a real name (a home domain) the certificate is already trusted, so there is nothing to install; .local names and bare addresses still offer Yard's authority. */
function onRealName(): boolean {
  const host = window.location.hostname;
  return host.includes('.') && !host.endsWith('.local') && !/^[\d.]+$/.test(host) && !host.includes(':');
}

export function SignInPage() {
  const signIn = useAuthStore((s) => s.signIn);
  // The public sign-in name: the code is required for everyone, and there is no way to trust Yard or set anything up from here.
  const gate = useAuthStore((s) => s.gate);
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [keep, setKeep] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      setKeepSignedIn(keep);
      await signIn({ name: name.trim(), password, ...(code ? { code } : {}) });
    } catch (err) {
      // A member with two-step on who left the code empty: the password was right, so say what is missing.
      if (needsCode(err)) setError('Enter the 6-digit code from your authenticator app.');
      else setError(requestErrorMessage(err, 'Yard did not answer. Check that the server is running, then try again.'));
      setCode('');
    } finally {
      setBusy(false);
    }
  };

  return (
    <YardAuthShell title="Welcome back" subtitle={gate ? 'Sign in to open your apps.' : 'Sign in to manage your apps, disks and backups on this server.'}>
      <form onSubmit={(event) => void submit(event)} className="flex flex-col gap-4" aria-label="Sign in">
        <FormError message={error} />
        <Field label="Name or e-mail" value={name} onChange={(e) => setName(e.target.value)} autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} required />
        <Field label="Password" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" required />
        <Field
          label="Code from your authenticator app"
          help={gate ? 'Required here. Two-step sign-in is set up in Yard at home.' : 'Admins always need it. Leave it empty if you haven’t set up two-step.'}
          required={gate}
          value={code}
          onChange={(e) => setCode(normalizeCode(e.target.value))}
          autoComplete="one-time-code"
          inputMode="numeric"
          pattern="[0-9]{6}|"
        />
        <KeepSignedIn checked={keep} onChange={setKeep} />
        <Submit busy={busy} busyLabel="Signing in…" disabled={!name.trim() || !password || (code.length > 0 && code.length < 6) || (gate && code.length < 6)}>
          Sign in
        </Submit>
        {gate ? <AuthHint>Signing in from outside needs two-step. Set it up in Yard at home.</AuthHint> : null}
        <AuthHint small>Forgot your password? Ask the person who runs this server to reset it.</AuthHint>
        {gate || onRealName() ? null : (
          <AuthHint>
            On your home network or tailnet?{' '}
            <a href={caCertificateUrl()} download="yard-local-ca.crt" className="font-medium text-[var(--coral-ink)] hover:underline">
              Trust Yard on this device
            </a>
          </AuthHint>
        )}
      </form>
    </YardAuthShell>
  );
}
