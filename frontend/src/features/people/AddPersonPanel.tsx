/**
 * @file AddPersonPanel.tsx
 * @description The form that adds a person, or adopts a Linux user Yard found, in the side panel: sign-in name, e-mail, role (Admin or Member), password, which shares they open (Files access), and for admins a Linux login (none, shell, shell and sudo) with SSH keys. An admin's authenticator key is shown once when the account is made. Adopting changes the Linux password to the one typed here, and turns the login shell off unless an admin is given a login.
 * Used by: the People page.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, type Authenticator, type FoundUser, type LoginChoice, type Person, type Role, type ShareChoice } from '@/api';
import { usePeopleStore } from '@/stores/peopleStore';
import { CORAL_BUTTON, OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { INPUT_CLASS, TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection } from '@/ui/Property';
import { AuthenticatorDialog } from './AuthenticatorDialog';
import { FilesAccess } from './FilesAccess';
import { LOGIN_CHOICES, ROLE_LABEL, emailProblem, keysFromText, nameProblem, passwordProblem } from './peopleText';


export function AddPersonPanel({ adopting }: { adopting?: FoundUser }) {
  const { create, adopt, open, announce } = usePeopleStore();
  const [linuxName, setLinuxName] = useState(adopting?.linuxName ?? '');
  const [name, setName] = useState(adopting?.name ?? '');
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role>('member');
  const [password, setPassword] = useState('');
  const [note, setNote] = useState('');
  const [login, setLogin] = useState<LoginChoice>(adopting?.canLogIn ? 'shell' : 'none');
  const [keys, setKeys] = useState('');
  const [grants, setGrants] = useState<Record<string, ShareChoice>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [shown, setShown] = useState<{ person: Person; authenticator: Authenticator } | null>(null);

  const nameError = linuxName && !adopting ? nameProblem(linuxName) : '';
  const emailError = email ? emailProblem(email) : '';
  const passwordError = password ? passwordProblem(password) : '';
  const ready = linuxName !== '' && !nameError && email !== '' && !emailError && password !== '' && !passwordError;
  const admin = role === 'admin';

  const finish = (person: Person) => open({ kind: 'person', id: person.id });

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!ready) return;
    setBusy(true);
    setError(null);
    try {
      const shares: Record<string, ShareChoice> = {};
      for (const [id, level] of Object.entries(grants)) if (level !== 'none') shares[id] = level;
      const input = {
        linuxName,
        name: name.trim() || linuxName,
        email: email.trim(),
        role,
        password,
        note,
        shares,
        ...(admin ? { login, sshKeys: login === 'none' ? [] : keysFromText(keys) } : {}),
      };
      const made = await (adopting ? adopt(input) : create(input));
      if (made.warnings.length > 0) announce([`${made.person.name} was added, with notes.`, ...made.warnings]);
      if (made.totpSecret && made.otpauthUrl) setShown({ person: made.person, authenticator: { totpSecret: made.totpSecret, otpauthUrl: made.otpauthUrl } });
      else finish(made.person);
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not add this person.'));
      setBusy(false);
    }
  };

  return (
    <form onSubmit={(event) => void submit(event)} aria-label={adopting ? `Adopt ${adopting.name}` : 'Add a person'} className="flex flex-col gap-3.5 p-[18px]">
      <TextField
        label="Sign-in name"
        placeholder="anna"
        value={linuxName}
        disabled={Boolean(adopting)}
        autoCapitalize="none"
        spellCheck={false}
        error={nameError || null}
        help={adopting ? 'The user that already exists on the server.' : 'Lowercase, no spaces. They sign in to Yard with it or with their e-mail.'}
        onChange={(e) => setLinuxName(e.target.value)}
      />
      <TextField label="Display name" value={name} maxLength={64} placeholder={linuxName || 'Anna Jansen'} onChange={(e) => setName(e.target.value)} />
      <TextField label="E-mail" type="email" autoComplete="off" autoCapitalize="none" spellCheck={false} value={email} error={emailError || null} placeholder="anna@example.com" help="One address per person. Apps use it to know who they are." onChange={(e) => setEmail(e.target.value)} />
      <div className="flex flex-col gap-1">
        <span className="text-[12.5px] font-medium text-[var(--ink-2)]">Role</span>
        <Segmented
          label="Role"
          value={role}
          onChange={setRole}
          options={[
            { value: 'member', label: ROLE_LABEL.member },
            { value: 'admin', label: ROLE_LABEL.admin },
          ]}
        />
        <PanelNote>{admin ? 'Signs in to Yard with an authenticator and can manage everything.' : 'Signs in to Yard to see their own account, apps and shares. Manages nothing.'}</PanelNote>
      </div>
      <TextField
        label="Password"
        type="password"
        autoComplete="new-password"
        value={password}
        error={passwordError || null}
        help={adopting ? 'This becomes their password for Yard and the server.' : 'At least 10 characters. The same password opens Yard and their shares.'}
        onChange={(e) => setPassword(e.target.value)}
      />
      <TextField label="Note" value={note} maxLength={200} placeholder="Anna’s laptop and phone" onChange={(e) => setNote(e.target.value)} />
      <FilesAccess who={name.trim() || linuxName || 'this person'} value={grants} onChange={(id, level) => setGrants((g) => ({ ...g, [id]: level }))} />
      {admin ? (
        <PanelSection title="Linux login">
          <PanelNote>A login on the server itself, over SSH or the terminal. Most admins don’t need one.</PanelNote>
          <Segmented fillOnPhone label="Linux login" value={login} onChange={setLogin} options={LOGIN_CHOICES} />
          {login !== 'none' ? (
            <div className="flex flex-col gap-1">
              <label htmlFor="new-ssh-keys" className="text-[12.5px] font-medium text-[var(--ink-2)]">
                SSH public keys, one per line (optional)
              </label>
              <textarea id="new-ssh-keys" value={keys} rows={3} spellCheck={false} autoCapitalize="none" placeholder="ssh-ed25519 AAAA… laptop" onChange={(e) => setKeys(e.target.value)} className={`${INPUT_CLASS} h-auto resize-y py-2 font-mono text-[12px]`} />
            </div>
          ) : null}
        </PanelSection>
      ) : null}
      {adopting && !(admin && login !== 'none') && adopting.canLogIn ? <PanelNote>{adopting.name} can log in on this server now. Without a Linux login, their login shell is turned off.</PanelNote> : null}
      <ErrorLine message={error} />
      <div className="flex gap-2">
        <button type="button" className={`${OUTLINE_BUTTON} flex-1`} onClick={() => open({ kind: 'none' })}>
          Cancel
        </button>
        <button type="submit" className={`${CORAL_BUTTON} flex-1`} disabled={!ready || busy}>
          {adopting ? 'Adopt' : 'Add person'}
        </button>
      </div>
      {shown ? (
        <AuthenticatorDialog
          person={shown.person}
          authenticator={shown.authenticator}
          onClose={() => {
            finish(shown.person);
          }}
        />
      ) : null}
    </form>
  );
}
