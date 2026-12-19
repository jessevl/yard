/**
 * @file SshSection.tsx
 * @description An admin's Linux login (none, shell, shell and sudo) and, with a login, SSH keys in the person panel. Keys go in a marked block of the person's authorized_keys; turning SSH off keeps the keys in Yard but empties the block. Yard manages keys only: who may log in over SSH is still sshd's own setting.
 * Used by: PersonPanel.
 */
import { useState } from 'react';
import { requestErrorMessage, type Person } from '@/api';
import { Lock } from '@/icons/chrome';
import { usePeopleStore } from '@/stores/peopleStore';
import { CORAL_BUTTON, Segmented } from '@/ui/controls';
import { INPUT_CLASS } from '@/ui/fields';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { LOGIN_CHOICES, keyLabel, keysFromText } from './peopleText';

export function SshSection({ person, onError }: { person: Person; onError: (message: string | null) => void }) {
  const update = usePeopleStore((s) => s.update);
  const [text, setText] = useState(person.sshKeys.join('\n'));
  const [busy, setBusy] = useState(false);

  const apply = async (patch: Parameters<typeof update>[1], fallback: string) => {
    setBusy(true);
    onError(null);
    try {
      await update(person.id, patch);
    } catch (reason) {
      onError(requestErrorMessage(reason, fallback));
    } finally {
      setBusy(false);
    }
  };
  const keys = keysFromText(text);
  const dirty = keys.join('\n') !== person.sshKeys.join('\n');

  const hasLogin = person.login !== 'none';
  return (
    <PanelSection title="Linux login">
      <Segmented fillOnPhone label="Linux login" value={person.login} options={LOGIN_CHOICES} onChange={(login) => login !== person.login && void apply({ login }, 'Yard could not change the Linux login.')} />
      {person.owner ? <PanelNote>The owner keeps a login on the server.</PanelNote> : null}
      {person.loginPending ? <PanelNote>The login’s password is set at {person.name}’s next sign-in, or when you reset their password.</PanelNote> : null}
      {!hasLogin ? <PanelNote>No login on the server. SSH keys and sudo need one.</PanelNote> : null}
      {hasLogin ? (
        <>
      <label className="flex min-h-10 items-center gap-2.5 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-1.5 text-[13px] text-[var(--ink)]">
        <input type="checkbox" checked={person.ssh} disabled={busy || (!person.ssh && person.sshKeys.length === 0)} onChange={(e) => void apply({ sshEnabled: e.target.checked }, 'Yard could not change SSH.')} />
        SSH keys are active
      </label>
      <div className="flex flex-col gap-1.5">
        <label htmlFor={`ssh-keys-${person.id}`} className="text-[12.5px] font-medium text-[var(--ink-2)]">
          Public keys, one per line
        </label>
        <textarea
          id={`ssh-keys-${person.id}`}
          value={text}
          rows={4}
          spellCheck={false}
          autoCapitalize="none"
          placeholder="ssh-ed25519 AAAA… laptop"
          onChange={(e) => setText(e.target.value)}
          className={`${INPUT_CLASS} h-auto resize-y py-2 font-mono text-[12px]`}
        />
        <button
          type="button"
          className={`${CORAL_BUTTON} self-start`}
          disabled={busy || !dirty}
          onClick={() => void apply({ sshKeys: keys, ...(keys.length > 0 ? { sshEnabled: true } : {}) }, 'Yard could not save the keys.')}
        >
          Save keys
        </button>
      </div>
      {person.sshKeys.map((key) => (
        <Property key={key} icon={Lock} label="Key">
          <span className="truncate font-mono text-[12px]" title={key}>
            {keyLabel(key)}
          </span>
        </Property>
      ))}
      <PanelNote>Keys go in a marked block of ~/.ssh/authorized_keys; Yard never touches the lines outside it. Who may log in over SSH is still set in sshd’s own settings.</PanelNote>
        </>
      ) : null}
    </PanelSection>
  );
}
