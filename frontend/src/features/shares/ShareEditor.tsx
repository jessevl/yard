/**
 * @file ShareEditor.tsx
 * @description The share editor as the side panel: name and folder; who can open it (per person No access, Read or Read and write, and guests); the recycle bin with its retention; Time Machine with a size limit; and for a saved share its copyable connection paths. Cancel and Save sit at the bottom; deleting a share asks in a named dialog that says the files stay. The server checks everything again; its message is shown as it came.
 * Used by: SharesPage, inside the shell's side panel.
 */
import { useState, type FormEvent } from 'react';
import { requestErrorMessage, type Share } from '@/api';
import { useSharesStore } from '@/stores/sharesStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { CORAL_BUTTON, OUTLINE_BUTTON, Segmented } from '@/ui/controls';
import { SelectField, TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection } from '@/ui/Property';
import { Avatar } from './Avatars';
import { ConnectPaths } from './ConnectPaths';
import { FolderPermissions } from './FolderPermissions';
import { SwitchRow } from './fields';
import { emptyForm, formProblem, toForm, toInput, type AccessChoice, type ShareForm } from './shareForm';

const CHOICES: { value: AccessChoice; label: string }[] = [
  { value: 'none', label: 'No access' },
  { value: 'read', label: 'Read' },
  { value: 'write', label: 'Read and write' },
];

interface Props {
  share: Share | null;
  /** The folder a new share starts with (from "Share this folder"). */
  initialFolder?: string;
  onClose: () => void;
}

export function ShareEditor({ share, initialFolder, onClose }: Props) {
  const { folders, people } = useSharesStore();
  const [form, setForm] = useState<ShareForm>(() => (share ? toForm(share) : { ...emptyForm(), folder: initialFolder ?? '' }));
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);

  const set = (change: Partial<ShareForm>) => setForm((current) => ({ ...current, ...change }));
  const problem = formProblem(form);
  const folder = folders.find((f) => f.id === form.folder);

  const save = async (event: FormEvent) => {
    event.preventDefault();
    if (problem) return;
    setSaving(true);
    setError(null);
    try {
      await useSharesStore.getState().save(share?.id ?? null, toInput(form));
      onClose();
    } catch (reason) {
      setError(requestErrorMessage(reason, 'Yard could not save the share.'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={(event) => void save(event)} aria-label={share ? `Edit share ${share.name}` : 'New share'} className="flex flex-col gap-3.5 p-[18px]" data-testid="share-panel">
      <PanelSection title="Share">
        <TextField label="Name on the network" placeholder="Media" autoCapitalize="none" spellCheck={false} help="What people see: \\host\Name." value={form.name} onChange={(event) => set({ name: event.target.value })} />
        <SelectField label="Folder" help={folder ? folder.path : 'The folders you made under Storage.'} value={form.folder} onChange={(event) => set({ folder: event.target.value })}>
          <option value="">Pick a folder…</option>
          {folders.map((f) => (
            <option key={f.id} value={f.id}>
              {f.name} · {f.disk}
            </option>
          ))}
        </SelectField>
        <SwitchRow label="Visible in the network browser" description="Off hides it from Network and Finder lists; people can still type its path." checked={form.browseable} onChange={(browseable) => set({ browseable })} />
      </PanelSection>

      <PanelSection title="Who can open it">
        {people.length === 0 ? <PanelNote>There is nobody to give access to yet. Add people first.</PanelNote> : null}
        {people.map((person) => (
          <div key={person.id} className="flex flex-wrap items-center gap-2.5 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-1.5">
            <Avatar name={person.linuxName} size={24} />
            <span className="min-w-0 flex-[1_1_90px]">
              <span className="block truncate text-[13.5px] font-[550] text-[var(--ink)]">{person.linuxName}</span>
              <span className="block text-xs text-[var(--ink-2)]">{person.role === 'admin' ? 'Admin' : 'Member'}</span>
            </span>
            <Segmented fillOnPhone options={CHOICES} value={form.access[person.id] ?? 'none'} label={`Access for ${person.linuxName}`} onChange={(value) => set({ access: { ...form.access, [person.id]: value } })} />
          </div>
        ))}
        <SwitchRow
          label="Allow guests"
          description={form.timeMachine ? 'A Time Machine share is never open to guests.' : 'Anyone on your network can read it without a password. Guests can never change files. Off unless you need it.'}
          checked={form.guests && !form.timeMachine}
          disabled={form.timeMachine}
          onChange={(guests) => set({ guests })}
        />
      </PanelSection>

      <PanelSection title="Recycle bin">
        <SwitchRow
          label="Keep deleted files"
          description={form.timeMachine ? 'A Time Machine share has no recycle bin.' : 'They move to a hidden .recycle folder in the share, and Yard empties it once they are older than the days below.'}
          checked={form.recycle && !form.timeMachine}
          disabled={form.timeMachine}
          onChange={(recycle) => set({ recycle })}
        />
        {form.recycle && !form.timeMachine ? <TextField label="Keep for (days)" inputMode="numeric" className="max-w-[160px]" value={form.recycleDays} onChange={(event) => set({ recycleDays: event.target.value })} /> : null}
      </PanelSection>

      <PanelSection title="Time Machine">
        <SwitchRow
          label="Offer this share to Macs as a backup disk"
          description="Macs list it under Time Machine. Give each Mac its own person and share if you want to limit each one."
          checked={form.timeMachine}
          onChange={(timeMachine) => set({ timeMachine })}
        />
        {form.timeMachine ? (
          <TextField label="Size limit (GB)" inputMode="numeric" className="max-w-[200px]" placeholder="No limit" help="Time Machine removes its oldest backups to stay under it." value={form.tmQuotaGB} onChange={(event) => set({ tmQuotaGB: event.target.value })} />
        ) : null}
      </PanelSection>

      {share?.permissions === 'needsFix' ? <FolderPermissions share={share} /> : null}

      {share ? <ConnectPaths share={share} /> : null}

      <ErrorLine message={error} />
      {problem ? (
        <p role="status" className="text-[13px] text-[var(--ink-2)]">
          {problem}
        </p>
      ) : null}
      <div className="flex gap-2">
        <button type="button" onClick={onClose} className={`${OUTLINE_BUTTON} flex-1`}>
          Cancel
        </button>
        <button type="submit" disabled={saving || problem !== ''} className={`${CORAL_BUTTON} flex-1`}>
          {saving ? 'Saving…' : 'Save'}
        </button>
      </div>
      {share ? (
        <button type="button" onClick={() => setConfirmDelete(true)} className={`${OUTLINE_BUTTON} self-start`}>
          Delete share…
        </button>
      ) : null}
      {share && confirmDelete ? <DeleteShareDialog share={share} onClose={() => setConfirmDelete(false)} onDeleted={onClose} /> : null}
    </form>
  );
}

/** Deleting a share stops serving it; the folder and its files stay. Also used by the row menu. */
export function DeleteShareDialog({ share, onClose, onDeleted }: { share: Share; onClose: () => void; onDeleted?: () => void }) {
  return (
    <ConfirmDialog
      title={`Delete share ${share.name}`}
      actionLabel="Delete share"
      onConfirm={async () => {
        const problem = await useSharesStore.getState().remove(share.id);
        if (!problem) onDeleted?.();
        return problem;
      }}
      onClose={onClose}
    >
      <p>
        Yard stops sharing <b>{share.name}</b>, so computers can no longer open it as <span className="font-mono">{share.paths.windows}</span>. The folder <span className="font-mono">{share.folderPath}</span> and every file in it stay where they are, and who had access is forgotten.
      </p>
    </ConfirmDialog>
  );
}
