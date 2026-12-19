/**
 * @file AdoptDialog.tsx
 * @description Adopt an unmanaged compose project. Nothing restarts: the project keeps its containers. "Copy" puts the compose file under Yard's apps folder and leaves the original; "Link" makes Yard's folder a link to the original directory, which is what projects with relative data folders need. The server refuses the unsuitable mode with a reason, which is shown as it is.
 * Used by: AppDetailPage and the Apps list.
 */
import { useState } from 'react';
import { adoptApp, requestErrorMessage, type AdoptMode, type App } from '@/api';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';

export function AdoptDialog({ app, onClose, onAdopted }: { app: App; onClose: () => void; onAdopted: (slug: string) => void }) {
  const [mode, setMode] = useState<AdoptMode>('copy');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const adopt = async () => {
    setBusy(true);
    setError(null);
    try {
      const result = await adoptApp({ project: app.project ?? app.slug, mode });
      onAdopted(result.app.slug);
    } catch (e) {
      setError(requestErrorMessage(e, 'Yard could not adopt this app.'));
      setBusy(false);
    }
  };

  return (
    <Dialog
      title={`Adopt ${app.name}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} disabled={busy} onClick={() => void adopt()}>
            {busy ? 'Adopting…' : 'Adopt'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
        <p>
          Yard will manage, update and back up this app. Nothing is restarted.
        </p>
        <p className="text-[12.5px] text-[var(--ink-2)]">
          Details: it was started from a compose project in <span className="font-mono text-[12px]">{app.workingDir}</span>.
        </p>
        <fieldset className="flex flex-col gap-2">
          <legend className="sr-only">How to take it over</legend>
          <label className="flex items-start gap-2.5 rounded-[var(--radius-tree)] border border-[var(--line)] p-3">
            <input type="radio" name="adopt-mode" checked={mode === 'copy'} onChange={() => setMode('copy')} className="mt-1" />
            <span>
              <b className="block font-semibold">Copy</b>
              <span className="text-[12.5px] text-[var(--ink-2)]">Yard keeps its own copy of the app’s settings. The original stays as it is. Not for apps with data folders next to their settings.</span>
            </span>
          </label>
          <label className="flex items-start gap-2.5 rounded-[var(--radius-tree)] border border-[var(--line)] p-3">
            <input type="radio" name="adopt-mode" checked={mode === 'link'} onChange={() => setMode('link')} className="mt-1" />
            <span>
              <b className="block font-semibold">Link</b>
              <span className="text-[12.5px] text-[var(--ink-2)]">Keeps the settings where they are; changes in Yard change the original. Needs the folder to be under /srv/yard.</span>
            </span>
          </label>
        </fieldset>
        <ErrorLine message={error} />
      </div>
    </Dialog>
  );
}
