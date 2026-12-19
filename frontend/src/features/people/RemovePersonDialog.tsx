/**
 * @file RemovePersonDialog.tsx
 * @description Removing a person: their Linux and Samba accounts and Yard's record go, their files stay. The person's name must be typed before the button works (AGENTS.md: nothing destructive without a typed confirmation). A home directory can be moved to a folder on the same disk; otherwise it stays in /home.
 * Used by: PersonPanel.
 */
import { useState } from 'react';
import { requestErrorMessage, type Person } from '@/api';
import { useAccessStore } from '@/stores/accessStore';
import { usePeopleStore } from '@/stores/peopleStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { Segmented } from '@/ui/controls';
import { TextField } from '@/ui/fields';

export function RemovePersonDialog({ person, onClose }: { person: Person; onClose: () => void }) {
  const remove = usePeopleStore((s) => s.remove);
  const [move, setMove] = useState(false);
  const [folder, setFolder] = useState('');
  const apps = useAccessStore((s) => s.apps);
  const rows = useAccessStore((s) => s.people[person.id]);
  // Per installed app the person has: keep what they made, or delete it.
  const [data, setData] = useState<Record<string, 'keep' | 'delete'>>({});
  const theirApps = apps.filter((a) => (rows?.apps[a.id]?.role ?? '') !== '');
  const hasHome = Boolean(person.home && person.home.startsWith('/home/'));

  const submit = async (typed: string): Promise<string | null> => {
    try {
      await remove(person.id, typed, move ? folder.trim() : '', data);
      return null;
    } catch (reason) {
      return requestErrorMessage(reason, 'Yard could not remove this person.');
    }
  };

  return (
    <ConfirmDialog title={`Remove ${person.name}`} actionLabel={`Remove ${person.name}`} word={person.linuxName} disabled={move && !folder.trim()} onConfirm={submit} onClose={onClose}>
      <p>
        {person.name}’s sign-in to Yard and to the shares is removed with their record{person.login !== 'none' ? ', and so is their login on the server' : ''}. Their files are kept; nothing is deleted.
      </p>
      {theirApps.length > 0 ? (
        <fieldset className="flex flex-col gap-2">
          <legend className="text-[13px] font-medium text-[var(--ink)]">What they made in the apps</legend>
          {theirApps.map((app) => (
            <div key={app.id} className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 flex-[1_1_90px] text-[13.5px] text-[var(--ink)]">{app.name}</span>
              <Segmented
                label={`What happens to ${person.name}’s things in ${app.name}`}
                options={[{ value: 'keep', label: 'Keep their things' }, { value: 'delete', label: 'Delete their things' }]}
                value={data[app.id] ?? 'keep'}
                onChange={(value) => setData((d) => ({ ...d, [app.id]: value }))}
              />
            </div>
          ))}
        </fieldset>
      ) : null}
      {hasHome ? (
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">Where the files go</legend>
          <label className="flex items-start gap-2.5">
            <input type="radio" name="files" checked={!move} onChange={() => setMove(false)} className="mt-1" />
            <span>
              Leave the files in <span className="font-mono text-[12.5px]">{person.home}</span>
            </span>
          </label>
          <label className="flex items-start gap-2.5">
            <input type="radio" name="files" checked={move} onChange={() => setMove(true)} className="mt-1" />
            <span>Move that folder into another folder on the same disk</span>
          </label>
          {move ? <TextField label="Folder" value={folder} placeholder="/srv/archive" autoCapitalize="none" spellCheck={false} help={`The files end up in <folder>/${person.linuxName}. Under /srv, /mnt, /media or /home.`} onChange={(e) => setFolder(e.target.value)} /> : null}
        </fieldset>
      ) : (
        <p className="text-[12.5px] text-[var(--ink-2)]">{person.name} has no home folder. Files they own in shares stay where they are.</p>
      )}
    </ConfirmDialog>
  );
}
