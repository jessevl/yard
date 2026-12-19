/**
 * @file UnsavedTextGuard.tsx
 * @description The router blocker of a settings page: while any field holds typed text not saved yet (unsaved.ts), leaving the page asks "Leave without saving?" (Keep editing, Leave), and a reload or a closed tab asks the browser's way.
 * Based on reel@777b423:frontend/src/components/settings/UnsavedTextGuard.tsx
 * Used by: SettingsPage.
 */
import { useBlocker, useRouter } from '@tanstack/react-router';
import { Dialog } from '@/ui/Dialog';
import { DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { anyUnsavedText, useUnsavedStore } from './unsaved';

/** Only under a router: a page drawn on its own (a test) has nothing to leave. */
export function UnsavedTextGuard() {
  const router = useRouter({ warn: false }) as ReturnType<typeof useRouter> | null;
  return router ? <Guard /> : null;
}

function Guard() {
  const { proceed, reset, status } = useBlocker({ shouldBlockFn: anyUnsavedText, enableBeforeUnload: anyUnsavedText, withResolver: true });
  if (status !== 'blocked') return null;
  const leave = () => {
    useUnsavedStore.setState({ dirty: {} });
    proceed?.();
  };
  return (
    <Dialog
      title="Leave without saving?"
      size="sm"
      onClose={() => reset?.()}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={() => reset?.()} data-autofocus>
            Keep editing
          </button>
          <button type="button" className={DANGER_BUTTON} onClick={leave}>
            Leave
          </button>
        </>
      }
    >
      <p className="pb-2 pt-1 text-[13.5px] text-[var(--ink)]">What you typed is not saved yet.</p>
    </Dialog>
  );
}
