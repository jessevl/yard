/**
 * @file PersonCard.tsx
 * @description One person as a card: the avatar, name ("you" for yourself), Linux name, the role tag, and facts (shares, two-step sign-in, SSH, last seen). What was changed outside Yard shows as a warn status word with the sentence and the action that fixes it. The name opens the side panel; the menu keeps every action of the old table (details, reset password, new authenticator key, remove) reachable.
 * Used by: PeoplePage.
 */
import { useState } from 'react';
import { requestErrorMessage, type Person } from '@/api';
import { Fact, Facts } from '@frameer/components/ui/Facts';
import { FactTag } from '@frameer/components/ui/FactTag';
import { StatusWord } from '@frameer/components/ui/StatusWord';
import { usePeopleStore } from '@/stores/peopleStore';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { RowMenu, type RowMenuItem } from '@/ui/RowMenu';
import { AuthenticatorDialog } from './AuthenticatorDialog';
import { PasswordDialog } from './PasswordDialog';
import { PersonTile } from './PersonTile';
import { RemovePersonDialog } from './RemovePersonDialog';
import { RoleTag } from './RoleCard';
import { LOGIN_LABEL, flagFix, flagMessages, flagRow, lastSeenText, sshText } from './peopleText';

type Dialog = null | 'password' | 'remove' | { authenticator: { totpSecret: string; otpauthUrl: string } };

export function PersonCard({ person, selected, onOpen }: { person: Person; selected: boolean; onOpen: () => void }) {
  const { accept, resetAuthenticator } = usePeopleStore();
  const [dialog, setDialog] = useState<Dialog>(null);
  const [error, setError] = useState<string | null>(null);
  const admin = person.role === 'admin';
  const fix = flagFix(person.flags);
  const seen = lastSeenText(person);

  const run = async (action: () => Promise<void>, fallback: string) => {
    setError(null);
    try {
      await action();
    } catch (reason) {
      setError(requestErrorMessage(reason, fallback));
    }
  };

  const items: RowMenuItem[] = [
    { label: 'Open details', onSelect: onOpen },
    { label: 'Reset password…', onSelect: () => setDialog('password'), disabled: fix === 'remove' },
    ...(admin ? [{ label: 'New authenticator key…', onSelect: () => void run(async () => setDialog({ authenticator: await resetAuthenticator(person.id) }), 'Yard could not make a new authenticator key.') }] : []),
    { label: `Remove ${person.name}…`, danger: true, disabled: person.you || person.owner, onSelect: () => setDialog('remove') },
  ];

  return (
    <section
      data-testid={`person-${person.linuxName}`}
      aria-label={person.name}
      aria-current={selected ? true : undefined}
      className={`flex min-w-0 flex-col gap-3 rounded-[20px] border bg-[var(--paper)] p-4 ${selected ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)]'}`}
    >
      <div className="flex items-center gap-3">
        <PersonTile person={person} size={44} />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="truncate text-[15.5px] font-[650] text-[var(--ink)]">
            <button type="button" onClick={onOpen} className="max-w-full truncate rounded-sm text-left hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
              {person.name}
            </button>
            {person.you ? <span className="ml-1.5 text-[12.5px] font-medium text-[var(--ink-2)]">· you</span> : null}
          </span>
          <span className="truncate text-[12.5px] text-[var(--ink-2)]">{person.email}</span>
          {person.note ? <span className="text-[12.5px] text-[var(--ink-2)]">{person.note}</span> : null}
        </div>
        <RoleTag role={person.role} owner={person.owner} />
        <RowMenu label={`${person.name} actions`} items={items} />
      </div>

      <Facts>
        <Fact label="Shares">
          {person.shares.length === 0 ? (
            <span className="font-normal text-[var(--ink-2)]">None yet</span>
          ) : (
            <span className="flex flex-wrap justify-end gap-1.5">
              {person.shares.map((share) => (
                <FactTag key={share.name}>{`${share.name} · ${share.level === 'write' ? 'can change' : 'read only'}`}</FactTag>
              ))}
            </span>
          )}
        </Fact>
        {admin || person.totp ? (
          <Fact label="Two-step sign-in">
            <StatusWord tone={person.totp ? 'ok' : 'quiet'}>{person.totp ? 'On' : 'Off'}</StatusWord>
          </Fact>
        ) : null}
        {admin ? <Fact label="Linux login">{person.login === 'none' ? 'None' : `${LOGIN_LABEL[person.login]} · SSH ${sshText(person).toLowerCase()}`}</Fact> : null}
        {seen !== '—' ? <Fact label="Last seen">{person.you && seen === 'Now' ? 'Now · this browser' : seen}</Fact> : null}
        {person.flags.map((flag) => {
          const row = flagRow(flag.code);
          return (
            <Fact key={flag.code} label={row.label}>
              <StatusWord tone="warn">{row.word}</StatusWord>
            </Fact>
          );
        })}
      </Facts>

      {person.flags.length > 0 ? (
        <div role="alert" className="flex flex-wrap items-center gap-2">
          <p className="min-w-0 flex-[1_1_220px] text-[12.5px] text-[var(--ink-2)]">{flagMessages(person.flags).join(' ')}</p>
          {fix === 'password' ? (
            <button type="button" className={OUTLINE_BUTTON} onClick={() => setDialog('password')}>
              Set password…
            </button>
          ) : fix === 'remove' ? (
            <button type="button" className={OUTLINE_BUTTON} disabled={person.you} onClick={() => setDialog('remove')}>
              Remove…
            </button>
          ) : (
            <button type="button" className={OUTLINE_BUTTON} onClick={() => void run(() => accept(person.id), 'Yard could not accept the change.')}>
              Accept the change
            </button>
          )}
        </div>
      ) : null}
      <ErrorLine message={error} />

      {dialog === 'password' ? <PasswordDialog person={person} onClose={() => setDialog(null)} /> : null}
      {dialog === 'remove' ? <RemovePersonDialog person={person} onClose={() => setDialog(null)} /> : null}
      {dialog !== null && typeof dialog === 'object' ? <AuthenticatorDialog person={person} authenticator={dialog.authenticator} onClose={() => setDialog(null)} /> : null}
    </section>
  );
}
