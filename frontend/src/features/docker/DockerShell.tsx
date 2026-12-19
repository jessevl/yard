/**
 * @file DockerShell.tsx
 * @description A shell in one container, in a dialog. A thin twin of the Apps feature's shell dialog, because features never import each other; the terminal itself is the shared `ui/terminal` and loads only when the dialog opens. Closing the dialog closes the socket. Admins only, audited by the server (who opened a shell into what, never keystrokes).
 * Used by: DockerPage.
 */
import { lazy, Suspense } from 'react';
import { openShellTicket, type DockerContainerRow } from '@/api';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';

const Terminal = lazy(() => import('@/ui/terminal/Terminal').then((m) => ({ default: m.Terminal })));

export function DockerShell({ row, onClose }: { row: DockerContainerRow; onClose: () => void }) {
  const label = `Shell in ${row.name}`;
  return (
    <Dialog
      title={label}
      onClose={onClose}
      size="4xl"
      footer={
        <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
          Close the shell
        </button>
      }
    >
      <div className="flex flex-col gap-3 pb-2 pt-1">
        <Suspense fallback={<p className="text-[13px] text-[var(--ink-2)]">Loading the terminal…</p>}>
          <Terminal target={row.id} open={() => openShellTicket(row.id)} label={label} failText="Yard could not open a shell in this container." />
        </Suspense>
      </div>
    </Dialog>
  );
}
