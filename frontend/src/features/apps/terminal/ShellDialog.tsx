/**
 * @file ShellDialog.tsx
 * @description The container shell in a dialog: pick which running container of the app (when it has several), then the terminal. The terminal and xterm are loaded only when the dialog opens. Closing the dialog closes the socket, so the shell gets a hangup. Admins only, audited by the server (who opened a shell into what, never keystrokes).
 * Used by: AppDetailPage.
 */
import { lazy, Suspense, useState } from 'react';
import { openShellTicket, type Container } from '@/api';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { SelectField } from '@/ui/fields';

const Terminal = lazy(() => import('@/ui/terminal/Terminal').then((m) => ({ default: m.Terminal })));

export function ShellDialog({ containers, initialId, onClose }: { containers: readonly Container[]; initialId?: string; onClose: () => void }) {
  const running = containers.filter((c) => c.state === 'running');
  const [id, setId] = useState(running.find((c) => c.id === initialId)?.id ?? running[0]?.id ?? '');
  const chosen = running.find((c) => c.id === id);
  const label = chosen ? `Shell in ${chosen.service || chosen.name}` : 'Shell';

  return (
    <Dialog
      title={label}
      onClose={onClose}
      size="4xl"
      footer={
        <button id="shell-leave" type="button" className={OUTLINE_BUTTON} onClick={onClose}>
          Close the shell
        </button>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1">
        {running.length > 1 ? (
          <SelectField label="Container" value={id} onChange={(e) => setId(e.target.value)}>
            {running.map((c) => (
              <option key={c.id} value={c.id}>
                {c.service || c.name}
              </option>
            ))}
          </SelectField>
        ) : null}
        {chosen ? (
          <Suspense fallback={<p className="text-[13px] text-[var(--ink-2)]">Loading the terminal…</p>}>
            {/* A new container is a new session: the key makes the old terminal close its socket. */}
            <Terminal key={chosen.id} target={chosen.id} open={() => openShellTicket(chosen.id)} label={label} failText='Yard could not open a shell in this container.' />
          </Suspense>
        ) : (
          <p className="text-[13px] text-[var(--ink-2)]">No container of this app is running, so there is nothing to open a shell in.</p>
        )}
      </div>
    </Dialog>
  );
}
