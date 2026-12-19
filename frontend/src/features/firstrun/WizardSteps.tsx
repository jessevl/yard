/**
 * @file WizardSteps.tsx
 * @description The steps list on the left of the first-run dialog: the number, a tick for a done step, the word "Skipped" for a skipped one, and the current step marked for screen readers too. Once signed in the steps are buttons, so any step can be opened (to do a skipped one), and "Skip setup" closes the wizard for good.
 * Used by: SetupWizard.
 */
import { Button } from '@frameer/components';
import type { Health, StepId, StepStatus } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';
import { doneDetail, footerText, WIZARD_STEPS, type WizardStepId } from '@/lib/wizardSteps';

function Check() {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" className="h-3.5 w-3.5" fill="none" stroke="currentColor" strokeWidth={2.4} strokeLinecap="round" strokeLinejoin="round">
      <path d="m5 12 5 5 9-10" />
    </svg>
  );
}

interface Props {
  current: WizardStepId | null;
  steps: Readonly<Record<StepId, StepStatus>>;
  signedIn: boolean;
  health: Health | null;
  onGo: (id: WizardStepId) => void;
  onSkipAll: () => void;
}

export function WizardSteps({ current, steps, signedIn, health, onGo, onSkipAll }: Props) {
  const draft = useWizardStore((s) => s.draft);
  const hostname = draft && !draft.skipped ? draft.hostname : '';
  const user = useAuthStore((s) => s.me?.linuxName ?? '');
  const doneCtx = { hostname, timezone: draft && !draft.skipped ? draft.timezone : '', user };
  const currentIndex = WIZARD_STEPS.findIndex((step) => step.id === current);
  const total = WIZARD_STEPS.length;
  const position = currentIndex < 0 ? 0 : currentIndex + 1;
  return (
    <>
      <div className="flex w-full flex-col gap-2 border-b border-[var(--line)] bg-[var(--paper-2)] px-[22px] py-3.5 sm:hidden" data-testid="wizard-compact">
        <span className="text-sm font-[550] text-[var(--ink)]">
          Step {position} of {total} · {WIZARD_STEPS[currentIndex]?.title ?? ''}
        </span>
        <div role="progressbar" aria-label="Setup progress" aria-valuemin={1} aria-valuemax={total} aria-valuenow={position} className="h-1.5 overflow-hidden rounded-full bg-[var(--paper-3)]">
          <div className="h-full rounded-full bg-[var(--coral-strong)]" style={{ width: `${(position / total) * 100}%` }} />
        </div>
      </div>
    <nav aria-label="Setup steps" className="hidden flex-[1_1_240px] flex-col gap-1 border-b border-[var(--line)] bg-[var(--paper-2)] px-[22px] py-6 sm:flex sm:border-b-0 sm:border-r">
      <span className="mb-2 text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">{hostname ? `Set up ${hostname}` : 'Set up Yard'}</span>
      <ol className="flex flex-col gap-1">
        {WIZARD_STEPS.map((step, index) => {
          // Before the account exists, only the account step is behind; after it, a step's own status says.
          const status: StepStatus = step.id === 'code' || step.id === 'account' ? (signedIn || (step.id === 'code' && current === 'account') ? 'done' : 'todo') : step.id === 'name' && !signedIn ? (index < currentIndex ? 'done' : 'todo') : (steps[step.id as StepId] ?? 'todo');
          const done = status === 'done';
          const skipped = status === 'skipped';
          const now = step.id === current;
          const content = (
            <>
              <span
                className={`flex h-6 w-6 flex-shrink-0 items-center justify-center rounded-full text-xs font-semibold ${
                  done ? 'bg-[var(--coral-strong)] text-[var(--color-button-primary-text)]' : now ? 'bg-[var(--paper)] text-[var(--coral-ink)] shadow-[inset_0_0_0_1.5px_var(--coral)]' : 'bg-[var(--paper-3)] text-[var(--ink-2)]'
                }`}
              >
                {done ? <Check /> : index + 1}
                {done ? <span className="sr-only">Done:</span> : null}
              </span>
              <span className="flex min-w-0 flex-col text-left">
                <b className={`text-sm font-[550] ${now || done ? 'text-[var(--ink)]' : 'text-[var(--ink-2)]'}`}>{step.title}</b>
                <span className="text-[12.5px] text-[var(--ink-2)]">{skipped ? 'Skipped. You can do it later.' : (done ? doneDetail(step.id, doneCtx) : null) ?? step.detail}</span>
              </span>
            </>
          );
          const clickable = signedIn && step.id !== 'account' && step.id !== 'code';
          return (
            <li key={step.id} aria-current={now ? 'step' : undefined}>
              {clickable ? (
                <button type="button" onClick={() => onGo(step.id)} className="flex w-full items-start gap-3 rounded-[var(--radius-tree)] px-1 py-2 hover:bg-[var(--paper-3)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                  {content}
                </button>
              ) : (
                <div className="flex items-start gap-3 rounded-[var(--radius-tree)] px-1 py-2">{content}</div>
              )}
            </li>
          );
        })}
      </ol>
      <span className="flex-1" />
      {signedIn ? (
        <div className="mt-4">
          <Button type="button" variant="secondary" size="sm" onClick={onSkipAll}>
            Skip setup
          </Button>
          <p className="mt-1.5 text-[12.5px] text-[var(--ink-2)]">You can open it again from Host.</p>
        </div>
      ) : null}
      {health ? (
        <p className="mt-5 text-[12.5px] text-[var(--ink-2)]" data-testid="wizard-footer">
          {footerText(health, signedIn)}
        </p>
      ) : null}
    </nav>
    </>
  );
}
