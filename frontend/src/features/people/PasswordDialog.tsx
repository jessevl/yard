/**
 * @file PasswordDialog.tsx
 * @description Sets a person's password on Linux, Samba and Yard together. The server reports which system failed when a step does; its message is shown as it came.
 * Used by: PersonPanel.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, type Person } from '@/api';
import { usePeopleStore } from '@/stores/peopleStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { passwordProblem } from './peopleText';

export function PasswordDialog({ person, onClose }: { person: Person; onClose: () => void }) {
  const setPassword = usePeopleStore((s) => s.setPassword);
  const [value, setValue] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const problem = value ? passwordProblem(value) : '';

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!value || problem) return;
    setBusy(true);
    setError(null);
    try {
      await setPassword(person.id, value);
      onClose();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not set the password.'));
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={`Reset ${person.name}’s password`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form="password-form" className={CORAL_BUTTON} disabled={busy || !value || Boolean(problem)}>
            Set password
          </button>
        </>
      }
    >
      <form id="password-form" onSubmit={(event) => void submit(event)} className="flex flex-col gap-3 pb-2 pt-1">
        <p className="text-[13.5px] text-[var(--ink)]">
          The new password opens the shares{person.role === 'admin' ? ', Yard and SSH' : ''}. {person.role === 'admin' ? 'Yard signs them out everywhere.' : ''}
        </p>
        <TextField label="New password" type="password" autoComplete="new-password" data-autofocus value={value} error={problem || null} help="At least 10 characters." onChange={(e) => setValue(e.target.value)} />
        <ErrorLine message={error} />
      </form>
    </Dialog>
  );
}
