/**
 * @file SuiteAnswers.tsx
 * @description The answers an install hands to a suite app: the household's name, the admin's name and the admin's e-mail. The last two come from the signed-in Yard account, which is what the apps know the person by, so they are asked only when the account has no e-mail. The app creates its first admin from them without a password. The time zone comes from Yard's own settings.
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
  const me = useAuthStore((s) => s.me);
  const account = me?.linuxName ?? '';
  const email = me?.email ?? '';
  // Start from the account: its name ("sam" as "Sam") and its e-mail.
  useEffect(() => {
    const now = useSuiteStore.getState().form;
    if (account && now.adminName === '') setForm({ adminName: account.charAt(0).toUpperCase() + account.slice(1) });
    if (email && now.email === '') setForm({ email });
  }, [account, email, setForm]);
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
      {email ? (
        <p className="text-[12.5px] text-[var(--ink-2)]">
          {me?.owner ? 'You become the admin of each app.' : 'This server’s owner becomes the admin of each app.'} The apps use your Yard account ({email}): there is no other password.
        </p>
      ) : (
        <>
          <TextField label="Your name" value={form.adminName} onChange={(e) => setForm({ adminName: e.target.value })} autoComplete="name" onBlur={leave('admin')} error={fieldError('admin', problem({ adminName: form.adminName }) !== null, 'Give the admin a name.')} />
          <TextField label="Your e-mail" type="email" value={form.email} onChange={(e) => setForm({ email: e.target.value })} help="The apps know you by it." autoComplete="email" onBlur={leave('email')} error={fieldError('email', problem({ email: form.email }) !== null, 'Give the admin an e-mail address, like sam@example.com.', form.email.includes('@'))} />
        </>
      )}
    </fieldset>
  );
}
