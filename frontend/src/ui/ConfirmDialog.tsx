/**
 * @file ConfirmDialog.tsx
 * @description The one confirmation dialog for anything that loses data or takes something down (AGENTS.md: nothing destructive without a clear confirmation naming what is lost). The children say exactly what is lost and what stays; with `word` a field asks for it to be typed and the danger button stays off until it matches (exactly, unless `ignoreCase`); without `word` it is a plain two-button confirmation. `onConfirm` resolves with the problem in words (shown in the dialog, which stays open) or null/undefined when the request was accepted, and the dialog then closes unless `keepOpen` is set (for callers that swap it for a progress dialog). Extra fields go in the children and can hold the button off through `disabled`. Enter in the field confirms.
 * Used by: Power, Host updates (restart), People (remove), Apps (remove), and every destructive Docker, Backups, Shares and Network action.
 *
 * Example:
 *   <ConfirmDialog title="Remove volume" word={volume.name} actionLabel="Remove volume" onConfirm={async () => (await remove()) ?? null} onClose={close}>
 *     <p>The data in this volume is deleted for good. No backup job covers it.</p>
 *   </ConfirmDialog>
 */
import { useState, type ReactNode } from 'react';
import { DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { ErrorLine } from '@/ui/Page';

interface Props {
  title: string;
  /** The danger button's label, naming the action ("Remove volume"). */
  actionLabel: string;
  /** What is lost, what stays, plus any extra fields. */
  children: ReactNode;
  /** The word to type (a name, `delete volumes`); leave out for a plain confirmation. */
  word?: string;
  /** Accept the word in any case. Names are exact by default. */
  ignoreCase?: boolean;
  /** Holds the button off for a reason the children know about (an empty required field). */
  disabled?: boolean;
  /** Resolves with the problem in words, or null/undefined when accepted. */
  onConfirm: (typed: string) => Promise<string | null | void>;
  onClose: () => void;
  /** Do not call onClose after success: the caller swaps this dialog for its own. */
  keepOpen?: boolean;
  /** For slow actions: the button reads this while the request runs and a status line says it is working ("Clearing…"). */
  busyLabel?: string;
}

export function ConfirmDialog({ title, actionLabel, children, word, ignoreCase = false, disabled = false, onConfirm, onClose, keepOpen = false, busyLabel }: Props) {
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const given = ignoreCase ? typed.trim().toLowerCase() : typed;
  const wanted = word === undefined ? '' : ignoreCase ? word.toLowerCase() : word;
  const ready = !disabled && (word === undefined || (wanted !== '' && given === wanted));

  const go = async () => {
    setBusy(true);
    setError(null);
    let problem: string | null | void;
    try {
      problem = await onConfirm(typed.trim());
    } catch (reason) {
      problem = reason instanceof Error ? reason.message : 'Yard could not do this.';
    }
    if (problem) {
      setError(problem);
      setBusy(false);
      return;
    }
    if (!keepOpen) onClose();
  };

  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
            Cancel
          </button>
          <button type="button" className={DANGER_BUTTON} disabled={!ready || busy} onClick={() => void go()}>
            {busy && busyLabel ? busyLabel : actionLabel}
          </button>
        </>
      }
    >
      <form
        className="flex flex-col gap-3.5 pb-2 pt-1 text-[13.5px] text-[var(--ink)]"
        onSubmit={(event) => {
          event.preventDefault();
          if (ready && !busy) void go();
        }}
      >
        {children}
        {word !== undefined ? <TextField label={`Type ${word} to confirm`} value={typed} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={(e) => setTyped(e.target.value)} /> : null}
        {busy && busyLabel ? (
          <p role="status" className="text-[13px] text-[var(--ink-2)]">
            {busyLabel} This can take a while; keep this window open.
          </p>
        ) : null}
        <ErrorLine message={error} />
      </form>
    </Dialog>
  );
}
