/**
 * @file SuiteAnswers.tsx
 * @description The three answers an install hands to a suite app: the household's name, the admin's name and the admin's e-mail. The app creates its first admin from them without a password; the person sets one through the setup link. The time zone comes from Yard's own settings.
 * Used by: the first-run apps step and the suite section of New app.
 */
import { useEffect, useState } from 'react';
import { useAuthStore } from '@/stores/authStore';
import { useSuiteStore } from '@/stores/suiteStore';
import { suiteFormProblem } from '@/lib/suiteForm';
import { TextField } from '@/ui/fields';

/** `submitted`: the person pressed Install, so every field that is wrong says so, even one never visited. */
export function SuiteAnswers({ submitted = false }: { submitted?: boolean }) {
  const form = useSuiteStore((s) => s.form);
  const setForm = useSuiteStore((s) => s.setForm);
  const account = useAuthStore((s) => s.me?.linuxName ?? '');
  // The person just made this account: offer its name ("sam" as "Sam") instead of an empty field.
  useEffect(() => {
    if (account && useSuiteStore.getState().form.adminName === '') setForm({ adminName: account.charAt(0).toUpperCase() + account.slice(1) });
  }, [account, setForm]);
  // A field complains once the person has left it, not only after Install.
  const [left, setLeft] = useState<Record<string, boolean>>({});
  const leave = (name: string) => () => setLeft((l) => ({ ...l, [name]: true }));
  // The e-mail also complains while it is typed, once it has an @ and is still not an address.
  const fieldError = (name: string, wrong: boolean, text: string, typing = false) => ((left[name] || submitted || typing) && wrong ? text : undefined);
  const problem = (patch: Partial<typeof form>) => suiteFormProblem({ householdName: 'x', adminName: 'x', email: 'a@b.c', ...patch });
  return (
    <fieldset className="flex max-w-[420px] flex-col gap-2.5">
      <legend className="mb-1 text-[12.5px] font-medium text-[var(--ink-2)]">The apps start with these answers</legend>
      <TextField label="Household name" value={form.householdName} onChange={(e) => setForm({ householdName: e.target.value })} placeholder="For example: The Bakkers" autoComplete="off" onBlur={leave('household')} error={fieldError('household', problem({ householdName: form.householdName }) !== null, 'Give the household a name.')} />
      <TextField label="Your name" value={form.adminName} onChange={(e) => setForm({ adminName: e.target.value })} autoComplete="name" onBlur={leave('admin')} error={fieldError('admin', problem({ adminName: form.adminName }) !== null, 'Give the admin a name.')} />
      <TextField label="Your e-mail" type="email" value={form.email} onChange={(e) => setForm({ email: e.target.value })} help="It is the admin’s sign-in in every app. Yard never learns a password." autoComplete="email" onBlur={leave('email')} error={fieldError('email', problem({ email: form.email }) !== null, 'Give the admin an e-mail address, like sam@example.com.', form.email.includes('@'))} />
    </fieldset>
  );
}
