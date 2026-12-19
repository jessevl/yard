/**
 * @file PersonPanel.tsx
 * @description The side panel of one person: their account, what was changed outside Yard and how to resolve it, name, e-mail and note, the role, the password and authenticator, the shares they open (Files access, saved on change), for admins the Linux login with SSH keys, and removal. Role is fixed once the person exists.
 * Used by: the People page.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, type Person, type Role, type ShareChoice } from '@/api';
import { KeyRound, Shield } from '@/icons/chrome';
import { usePeopleStore } from '@/stores/peopleStore';
import { CORAL_BUTTON, DANGER_BUTTON, OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { useSharesStore } from '@/stores/sharesStore';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { AuthenticatorDialog } from './AuthenticatorDialog';
import { PasswordDialog } from './PasswordDialog';
import { PersonTile } from './PersonTile';
import { RemovePersonDialog } from './RemovePersonDialog';
import { SshSection } from './SshSection';
import { AppAccess } from './AppAccess';
import { FilesAccess } from './FilesAccess';
import { emailProblem, flagMessages, ROLE_LABEL, sambaText } from './peopleText';

type Dialog = null | 'password' | 'remove' | { authenticator: { totpSecret: string; otpauthUrl: string } };

const ROLE_CHOICES: { value: Role; label: string }[] = [
  { value: 'member', label: ROLE_LABEL.member },
  { value: 'admin', label: ROLE_LABEL.admin },
];

/** Flags that only setting the password again can clear. */
const NEEDS_PASSWORD = new Set(['missing', 'samba-missing', 'partial']);

export function PersonPanel({ person }: { person: Person }) {
  const { update, accept, resetAuthenticator } = usePeopleStore();
  const [name, setName] = useState(person.name);
  const [email, setEmail] = useState(person.email);
  const [note, setNote] = useState(person.note);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const run = async (action: () => Promise<void>, fallback: string) => {
    setError(null);
    setSaved(false);
    try {
      await action();
    } catch (reason) {
      setError(requestErrorMessage(reason, fallback));
    }
  };
  const save = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      await update(person.id, { name: name.trim(), note, email: email.trim() });
      setSaved(true);
    }, 'Yard could not save the changes.');
  };
  const changed = name.trim() !== person.name || note !== person.note || email.trim() !== person.email;
  const emailError = email.trim() !== person.email && emailProblem(email) ? emailProblem(email) : null;
  const grants: Record<string, ShareChoice> = Object.fromEntries(person.shares.map((share) => [share.id, share.level as ShareChoice]));
  const setGrant = (shareId: string, level: ShareChoice) =>
    void run(async () => {
      await update(person.id, { shares: { ...grants, [shareId]: level } });
      void useSharesStore.getState().load();
    }, 'Yard could not change the shares.');
  const setRole = (role: Role) =>
    role !== person.role &&
    void run(async () => {
      const done = await update(person.id, { role });
      if (done.totpSecret && done.otpauthUrl) setDialog({ authenticator: { totpSecret: done.totpSecret, otpauthUrl: done.otpauthUrl } });
    }, 'Yard could not change the role.');
  const canAccept = person.flags.length > 0 && !person.flags.some((f) => NEEDS_PASSWORD.has(f.code));
  const missing = person.flags.some((f) => f.code === 'missing');
  const admin = person.role === 'admin';

  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="person-panel">
      <div className="flex items-center gap-3">
        <PersonTile person={person} size={32} />
        <span className="min-w-0">
          <span className="block truncate text-[14.5px] font-semibold text-[var(--ink)]">{person.name}</span>
          <span className="block truncate font-mono text-[12px] text-[var(--ink-2)]">{person.linuxName}</span>
        </span>
      </div>

      {person.flags.length > 0 ? (
        <div role="alert" className="flex flex-col gap-2 rounded-[var(--radius-tree)] px-3 py-2.5 text-[13px]" style={{ background: 'var(--hue-orange-fill)', color: 'var(--hue-orange-ink)' }}>
          <b className="font-semibold">Changed outside Yard</b>
          <ul className="flex list-disc flex-col gap-1 pl-4">
            {flagMessages(person.flags).map((message) => (
              <li key={message}>{message}</li>
            ))}
          </ul>
          {canAccept ? (
            <button type="button" className={`${OUTLINE_BUTTON} self-start`} onClick={() => void run(() => accept(person.id), 'Yard could not accept the change.')}>
              Accept the change
            </button>
          ) : missing ? (
            <span>Remove this person from the list, or add them again.</span>
          ) : (
            <span>Set the password again and it works everywhere.</span>
          )}
        </div>
      ) : null}

      <form className="flex flex-col gap-3" onSubmit={save} aria-label="Edit person">
        <TextField label="Name" value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
        <TextField label="E-mail" type="email" value={email} error={emailError} autoCapitalize="none" spellCheck={false} onChange={(e) => setEmail(e.target.value)} />
        <TextField label="Note" value={note} maxLength={200} placeholder="A device, a family member…" onChange={(e) => setNote(e.target.value)} />
        <div className="flex items-center gap-2.5">
          <button type="submit" className={CORAL_BUTTON} disabled={!changed || name.trim() === '' || Boolean(emailError)}>
            Save
          </button>
          {saved ? <span className="text-[12.5px] text-[var(--ink-2)]" role="status">Saved</span> : null}
        </div>
      </form>

      <div className="flex flex-wrap gap-2">
        <button type="button" className={OUTLINE_BUTTON} onClick={() => setDialog('password')} disabled={missing}>
          Reset password
        </button>
        {admin ? (
          <button
            type="button"
            className={OUTLINE_BUTTON}
            onClick={() => void run(async () => setDialog({ authenticator: await resetAuthenticator(person.id) }), 'Yard could not make a new authenticator key.')}
          >
            New authenticator key
          </button>
        ) : null}
      </div>

      <PanelSection title="Account">
        <Property icon={Shield} label="Role">
          {person.owner ? (
            'Owner'
          ) : person.you ? (
            ROLE_LABEL[person.role]
          ) : (
            <Segmented label="Role" value={person.role} options={ROLE_CHOICES} onChange={setRole} />
          )}
        </Property>
        <Property icon={KeyRound} label="Share sign-in">
          {sambaText(person.samba)}
        </Property>
        {person.owner ? <PanelNote>The owner set up this server. They stay an admin and can’t be removed.</PanelNote> : null}
        {person.shareUser ? <PanelNote>On Windows and Mac they sign in to shares with their name <span className="font-mono">{person.linuxName}</span> and their Yard password.</PanelNote> : null}
        {person.adopted ? <PanelNote>This account existed on the server before Yard and was adopted.</PanelNote> : null}
        <details className="text-[12.5px] text-[var(--ink-2)]">
          <summary className="cursor-pointer rounded-md py-1 font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">Advanced</summary>
          <p className="mt-1">{person.uid ? <>Account number on the server: <span className="font-mono">{person.uid}</span></> : 'This person is not a user on the server.'}</p>
        </details>
      </PanelSection>

      {admin ? <SshSection person={person} onError={setError} /> : null}

      <AppAccess person={person} />

      <FilesAccess who={person.name} value={grants} onChange={setGrant} />
      {person.samba === 'pending' && person.shares.length > 0 ? <PanelNote>{person.name} opens these shares after their next sign-in to Yard, or when you set their password again.</PanelNote> : null}

      <ErrorLine message={error} />

      <div className="flex flex-col gap-1.5">
        <button type="button" className={`${DANGER_BUTTON} w-full`} disabled={person.you || person.owner} onClick={() => setDialog('remove')}>
          Remove {person.name}
        </button>
        <PanelNote>{person.owner ? 'The owner can’t be removed.' : person.you ? 'You can’t remove yourself. Ask another admin.' : person.login !== 'none' ? `Removing keeps ${person.name}’s files; Yard asks where to move them.` : `Removing ${person.name} takes their access away; the share files stay.`}</PanelNote>
      </div>

      {dialog === 'password' ? <PasswordDialog person={person} onClose={() => setDialog(null)} /> : null}
      {dialog === 'remove' ? <RemovePersonDialog person={person} onClose={() => setDialog(null)} /> : null}
      {dialog !== null && typeof dialog === 'object' ? <AuthenticatorDialog person={person} authenticator={dialog.authenticator} onClose={() => setDialog(null)} /> : null}
    </div>
  );
}
