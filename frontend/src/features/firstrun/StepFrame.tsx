/**
 * @file StepFrame.tsx
 * @description The shared shape of a wizard step: a title and a sentence of what it is for, the step's content, and the row of actions at the bottom: "Back" on the left, "Skip for now" and the primary action on the right. A skipped step is not lost: it can be done later from the page it belongs to.
 * Used by: the wizard steps.
 */
import { useContext, type ReactNode } from 'react';
import { Button } from '@frameer/components';
import { Loader2 } from '@/icons/chrome';
import { BackContext } from './backContext';

export function StepFrame({ title, intro, children }: { title: string; intro: ReactNode; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-[18px]" aria-labelledby="step-title">
      <div>
        <h1 id="step-title" tabIndex={-1} className="text-2xl font-bold tracking-[-0.02em] text-[var(--ink)] focus:outline-none">
          {title}
        </h1>
        <p className="mt-1 text-[13.5px] text-[var(--ink-2)]">{intro}</p>
      </div>
      {children}
    </section>
  );
}

interface ActionsProps {
  /** Omitted for steps that cannot be skipped. */
  onSkip?: () => void;
  onContinue: () => void;
  continueLabel?: string;
  busy?: boolean;
  disabled?: boolean;
  busyLabel?: string;
  skipLabel?: string;
}

export function StepActions({ onSkip, onContinue, continueLabel = 'Continue', busy = false, disabled = false, busyLabel = 'Working…', skipLabel = 'Skip for now' }: ActionsProps) {
  const onBack = useContext(BackContext);
  return (
    <div className="flex items-center gap-2 pt-1 max-md:flex-col-reverse max-md:items-stretch [&>button]:max-md:w-full">
      {onBack ? (
        <Button type="button" variant="secondary" onClick={onBack} disabled={busy}>
          Back
        </Button>
      ) : null}
      <span className="flex-1 max-md:hidden" />
      {onSkip ? (
        <Button type="button" variant="secondary" onClick={onSkip} disabled={busy}>
          {skipLabel}
        </Button>
      ) : null}
      <Button type="button" variant="primary" onClick={onContinue} disabled={busy || disabled} aria-busy={busy}>
        {busy ? (
          <>
            <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
            {busyLabel}
          </>
        ) : (
          continueLabel
        )}
      </Button>
    </div>
  );
}
