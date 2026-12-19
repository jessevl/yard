/**
 * @file AzureFields.tsx
 * @description The fields of an Azure Blob Storage destination: storage account, container and an optional folder, then one choice between the account key and a SAS token (one field for the chosen one, never both), a one-line pointer to where the key is in the Azure portal, and "Other Azure cloud" for the endpoint suffix. A saved key or token is write-only: it is never shown, an empty field keeps it.
 * Used by: the destination dialog's Details step and the first-run restore.
 */
import { Segmented } from '@/ui/controls';
import { TextField } from '@/ui/fields';
import { isCustomSuffix, type AzureAuth, type AzureDraft } from '@/lib/azureForm';

interface Props<D extends AzureDraft> {
  draft: D;
  /** The setter of the form that holds the draft (its draft has more fields than these). */
  set: <K extends keyof D>(key: K, value: D[K]) => void;
  /** A key or token of this kind is already saved: an empty field keeps it. */
  saved?: AzureAuth | null;
}

const AUTH = [
  { value: 'key', label: 'Account key' },
  { value: 'sas', label: 'SAS token' },
] as const;

const GRID = 'grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(180px,1fr))]';

export function AzureFields<D extends AzureDraft>({ draft, set, saved = null }: Props<D>) {
  const put = set as unknown as (key: keyof AzureDraft, value: string | boolean) => void;
  const text = (key: Exclude<keyof AzureDraft, 'azureAuth' | 'customEndpoint'>) => ({ value: draft[key], onChange: (e: { target: { value: string } }) => put(key, e.target.value) });
  const kept = saved === draft.azureAuth;
  return (
    <>
      <div className={GRID}>
        <TextField label="Storage account" placeholder="myhomebackup" autoComplete="off" spellCheck={false} {...text('account')} required />
        <TextField label="Container" placeholder="yard-backup" autoComplete="off" spellCheck={false} {...text('container')} required />
        <TextField label="Folder in the container" placeholder="yard" autoComplete="off" spellCheck={false} {...text('folder')} />
      </div>
      <div className="flex flex-col gap-2">
        <span className="text-[12.5px] font-medium text-[var(--ink-2)]" aria-hidden="true">
          Sign in with
        </span>
        <div className="flex">
          <Segmented label="Sign in with" options={AUTH} value={draft.azureAuth} onChange={(v) => put('azureAuth', v)} fillOnPhone />
        </div>
        {draft.azureAuth === 'key' ? (
          <TextField
            label="Account key"
            type="password"
            autoComplete="new-password"
            spellCheck={false}
            {...text('accountKey')}
            help={kept ? 'Saved. Leave empty to keep it.' : 'Azure portal → Storage account → Security + networking → Access keys.'}
          />
        ) : (
          <TextField
            label="SAS token"
            type="password"
            autoComplete="new-password"
            spellCheck={false}
            placeholder="sv=2022-11-02&ss=b&…"
            {...text('sasToken')}
            help={kept ? 'Saved. Leave empty to keep it.' : 'Needs read, add, create, write, delete and list. It stops working when it expires.'}
          />
        )}
      </div>
      <details open={draft.endpointSuffix !== ''} className="text-[12.5px] text-[var(--ink-2)]">
        <summary className="cursor-pointer select-none py-1 font-medium">Other Azure cloud</summary>
        <div className="pt-2">
          <TextField label="Endpoint suffix" placeholder="core.windows.net" autoComplete="off" spellCheck={false} {...text('endpointSuffix')} help="Only for Azure China, Government or Azure Stack. Empty is the normal Azure." />
          {isCustomSuffix(draft.endpointSuffix) ? (
            <label className="mt-2 flex items-start gap-2 text-[12.5px] text-[var(--ink)]">
              <input type="checkbox" className="mt-0.5" checked={draft.customEndpoint} onChange={(e) => put('customEndpoint', e.target.checked)} />
              <span>
                Custom endpoint. This is not one of Azure’s own addresses, and your {draft.azureAuth === 'sas' ? 'SAS token' : 'account key'} will be sent to <strong>{draft.endpointSuffix.trim()}</strong>. Only tick this for an Azure Stack or an emulator you run.
              </span>
            </label>
          ) : null}
        </div>
      </details>
    </>
  );
}
