/**
 * @file DestinationDetailsStep.tsx
 * @description The Details step of Add a destination: the name and the fields of the chosen kind (a folder, the folder on a USB disk, an S3 endpoint with its keys, an SFTP server with its private key, Azure Blob Storage with its account, container and key or SAS token) with their help, and for a new destination the optional password of an existing repository. Keys and passwords are write-only: a saved one shows "Saved. Leave empty to keep it." and an empty field keeps it.
 * Used by: DestinationDialog.
 */
import { AzureFields } from '@/ui/AzureFields';
import { TextField } from '@/ui/fields';
import type { DestinationDraft } from './destinationForm';

interface Props {
  draft: DestinationDraft;
  editing: boolean;
  /** The destination being changed already has stored credentials. */
  hasSecret: boolean;
  set: <K extends keyof DestinationDraft>(key: K, value: DestinationDraft[K]) => void;
}

const GRID = 'grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(200px,1fr))]';

export function DestinationDetailsStep({ draft, editing, hasSecret, set }: Props) {
  const text = (key: Exclude<keyof DestinationDraft, 'customEndpoint'>) => ({ value: draft[key], onChange: (e: { target: { value: string } }) => set(key, e.target.value) });
  const kept = (has: boolean) => (editing && has ? 'Saved. Leave empty to keep it.' : undefined);
  return (
    <div className="flex flex-col gap-3">
      <TextField label="Name" placeholder="Backup disk" autoComplete="off" {...text('name')} required />

      {draft.kind === 'local' ? <TextField label="Folder" placeholder="/mnt/backup" spellCheck={false} {...text('path')} help="A folder on a disk other than where the apps live. Not under /srv/yard." required /> : null}

      {draft.kind === 'usb' ? <TextField label="Folder on the disk" {...text('subdir')} spellCheck={false} /> : null}

      {draft.kind === 's3' ? (
        <>
          <div className={GRID}>
            <TextField label="Endpoint" placeholder="https://fsn1.your-objectstorage.com" spellCheck={false} {...text('endpoint')} required />
            <TextField label="Bucket" spellCheck={false} {...text('bucket')} required />
            <TextField label="Region" spellCheck={false} {...text('region')} />
            <TextField label="Folder in the bucket" spellCheck={false} {...text('prefix')} />
          </div>
          <div className={GRID}>
            <TextField label="Access key" autoComplete="off" spellCheck={false} {...text('accessKey')} help={kept(hasSecret)} />
            <TextField label="Secret key" type="password" autoComplete="new-password" {...text('secretKey')} help={kept(hasSecret) ?? 'Sealed on this server and never shown again.'} />
          </div>
        </>
      ) : null}

      {draft.kind === 'sftp' ? (
        <>
          <div className={GRID}>
            <TextField label="Server" spellCheck={false} {...text('host')} required />
            <TextField label="Port" inputMode="numeric" {...text('port')} />
            <TextField label="User name" autoComplete="off" spellCheck={false} {...text('user')} required />
            <TextField label="Folder on the server" placeholder="/backups/yard" spellCheck={false} {...text('remotePath')} required />
          </div>
          <label className="flex flex-col gap-1 text-[12.5px] font-medium text-[var(--ink-2)]">
            Private key
            <textarea
              value={draft.privateKey}
              onChange={(e) => set('privateKey', e.target.value)}
              rows={4}
              spellCheck={false}
              autoComplete="off"
              placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
              className="w-full min-w-0 rounded-[var(--radius-tree)] border border-[var(--line-2)] bg-[var(--paper)] p-3 font-mono text-[12px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            />
            <span className="font-normal">{kept(hasSecret) ?? 'Sealed on this server and never shown again. The server’s host key is remembered the first time Yard connects.'}</span>
          </label>
        </>
      ) : null}

      {draft.kind === 'azure' ? <AzureFields draft={draft} set={set} saved={editing && hasSecret && draft.savedAuth ? draft.savedAuth : null} /> : null}

      {editing ? null : (
        <TextField label="Existing repository password (optional)" type="password" autoComplete="new-password" {...text('repoPassword')} help="Only to connect backups made by another Yard or restic. Leave empty for a new repository; Yard then derives the password from the recovery key." />
      )}
    </div>
  );
}
