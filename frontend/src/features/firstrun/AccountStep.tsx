/**
 * @file AccountStep.tsx
 * @description Wizard step 2: the first admin. The authenticator key (QR and typed), the name (it becomes your Linux login too, so it is kept lowercase), the password twice, and a code from the app, which proves the app works before the account exists. The form checks what it can first; the server's answer is shown as it comes.
 * Used by: SetupWizard.
 */
import { useRef, useState, type FormEvent } from 'react';
import { Button } from '@frameer/components';
import { fieldMessages, requestErrorMessage, type SetupStart } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { FormError } from '@frameer/shell/AuthShell';
import { Field, Submit } from '@/ui/AuthFields';
import { TotpQr } from '@/ui/TotpQr';
import { MIN_PASSWORD, normalizeCode, normalizeName, validateAccount, type AccountErrors, type AccountInput } from '@/lib/setupValidation';

const ORDER: readonly (keyof AccountInput)[] = ['name', 'email', 'password', 'confirm', 'code'];

export function AccountStep({ start, onBack, onDone }: { start: SetupStart; onBack: () => void; onDone: () => void }) {
  const completeSetup = useAuthStore((s) => s.completeSetup);
  const [input, setInput] = useState<AccountInput>({ name: '', email: '', password: '', confirm: '', code: '' });
  const [errors, setErrors] = useState<AccountErrors>({});
  const [busy, setBusy] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useRef<HTMLFormElement>(null);

  const set = (field: keyof AccountInput, value: string) => {
    setInput((current) => ({ ...current, [field]: value }));
    // A field's error goes away as soon as it is changed; the next submit checks again.
    if (errors[field]) setErrors((current) => ({ ...current, [field]: undefined }));
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setServerError(null);
    const found = validateAccount(input);
    setErrors(found);
    const first = ORDER.find((field) => found[field]);
    if (first) {
      form.current?.querySelector<HTMLInputElement>(`[name="${first}"]`)?.focus();
      return;
    }
    setBusy(true);
    try {
      await completeSetup({ setupToken: start.setupToken, name: input.name, email: input.email.trim(), password: input.password, totpCode: input.code });
      onDone();
    } catch (err) {
      // A refusal that names a field (the name is taken) shows on that field, in plain words.
      const onFields = fieldMessages(err);
      if (Object.keys(onFields).length > 0) setErrors(onFields as AccountErrors);
      else setServerError(requestErrorMessage(err, 'Yard did not answer. Check that the server is running, then try again.'));
      set('code', '');
    } finally {
      setBusy(false);
    }
  };

  return (
    <form ref={form} noValidate onSubmit={(event) => void submit(event)} className="flex flex-col gap-[18px]" aria-labelledby="setup-title">
      <div>
        <h1 id="setup-title" className="text-2xl font-bold tracking-[-0.02em] text-[var(--ink)]">
          Your account
        </h1>
        <p className="mt-1 text-[13.5px] text-[var(--ink-2)]">You are this server’s first admin. Signing in always takes your password and a code from your phone.</p>
      </div>
      <FormError message={serverError} />
      <TotpQr url={start.otpauthUrl} secret={start.totpSecret} />
      <div className="grid max-w-[560px] gap-4 sm:grid-cols-2">
        <div className="sm:col-span-2">
          <Field
            label="Name"
            name="name"
            value={input.name}
            onChange={(e) => set('name', normalizeName(e.target.value))}
            error={errors.name}
            help="It is the name you sign in with: lowercase letters, digits, - and _."
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            autoFocus
          />
        </div>
        <div className="sm:col-span-2">
          <Field label="E-mail" name="email" type="email" value={input.email} onChange={(e) => set('email', e.target.value)} error={errors.email} help="Apps on this server know you by it. You can also sign in with it." autoComplete="email" autoCapitalize="none" spellCheck={false} />
        </div>
        <Field label="Password" name="password" type="password" value={input.password} onChange={(e) => set('password', e.target.value)} error={errors.password} help={`At least ${MIN_PASSWORD} characters.`} autoComplete="new-password" />
        <Field label="Password again" name="confirm" type="password" value={input.confirm} onChange={(e) => set('confirm', e.target.value)} error={errors.confirm} autoComplete="new-password" />
        <div className="sm:col-span-2 sm:max-w-[270px]">
          <Field
            label="Code from the app"
            name="code"
            value={input.code}
            onChange={(e) => set('code', normalizeCode(e.target.value))}
            error={errors.code}
            help="The 6 digits it shows for Yard now."
            autoComplete="one-time-code"
            inputMode="numeric"
          />
        </div>
      </div>
      <div className="flex items-center gap-2">
        <Button type="button" variant="secondary" onClick={onBack}>
          Back
        </Button>
        <span className="flex-1" />
        <Submit busy={busy} busyLabel="Creating your account…">
          Create account
        </Submit>
      </div>
    </form>
  );
}
