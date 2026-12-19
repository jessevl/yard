/**
 * @file AuthenticatorDialog.tsx
 * @description The authenticator key of an admin, shown once: after adding an admin and after a new key was made. The key is only on this screen; closing it loses it, and a new one can be made from the person panel.
 * Used by: PersonPanel and AddPersonPanel.
 */
import type { Authenticator, Person } from '@/api';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TotpQr } from '@/ui/TotpQr';

export function AuthenticatorDialog({ person, authenticator, onClose }: { person: Pick<Person, 'name'>; authenticator: Authenticator; onClose: () => void }) {
  return (
    <Dialog
      title={`${person.name}’s authenticator`}
      onClose={onClose}
      footer={
        <button type="button" className={OUTLINE_BUTTON} data-autofocus onClick={onClose}>
          Done
        </button>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1">
        <TotpQr url={authenticator.otpauthUrl} secret={authenticator.totpSecret} />
        <p className="text-[13px] text-[var(--ink-2)]">Hand this to {person.name} now. It is not shown again. They enter a code from the app each time they sign in to Yard.</p>
      </div>
    </Dialog>
  );
}
