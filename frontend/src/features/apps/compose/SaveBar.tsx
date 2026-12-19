/**
 * @file SaveBar.tsx
 * @description The Revert and "Save and redeploy" bar over an app's compose draft, with the reason the save is off (an error in the file, a variable still without a value, nothing changed) and the server's refusal. The draft is the same one the Compose tab and the Settings tab edit, so both show the same bar.
 * Used by: the Compose tab and the Settings tab.
 */
import { deployCheck, unanswered } from '@/lib/composeDraft';
import { useComposeStore } from '@/stores/composeStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';

export function SaveBar({ name, intro, onRevert }: { name: string; intro: string; onRevert?: () => void }) {
  const s = useComposeStore();
  const missing = unanswered(s.analysis, s.edits, s.base);
  const check = deployCheck({ analysis: s.analysis, analyzing: s.analyzing, needsName: false, name, unanswered: missing });
  const changed = s.compose !== s.saved || Object.keys(s.edits).length > 0;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <p className="min-w-0 flex-[1_1_320px] text-[12.5px] text-[var(--ink-2)]">{intro}</p>
        <button
          type="button"
          className={OUTLINE_BUTTON}
          disabled={!changed}
          onClick={() => {
            useComposeStore.getState().setCompose(s.saved);
            useComposeStore.setState({ edits: {} });
            onRevert?.();
          }}
        >
          Revert
        </button>
        <button type="button" className={CORAL_BUTTON} disabled={!check.ok || !changed || s.submitting} aria-describedby="save-reason" onClick={() => void useComposeStore.getState().submit()}>
          {s.submitting ? 'Saving…' : 'Save and redeploy'}
        </button>
      </div>
      <p id="save-reason" className="text-[12.5px] text-[var(--ink-2)]" aria-live="polite">
        {check.ok ? (changed ? '' : 'Nothing has changed.') : check.reason}
      </p>
      <ErrorLine message={s.submitError} />
    </>
  );
}
