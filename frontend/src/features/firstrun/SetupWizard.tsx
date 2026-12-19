/**
 * @file SetupWizard.tsx
 * @description First run: the steps on the left of the dialog (name, setup code, account, then the rest), the current one on the right. Before the first admin exists it walks the name (a draft), the setup code and the account; once signed in it continues with disks, bringing data in, reaching Yard, backups and a first app, resuming at the first step still to do. Every step but the account can be skipped. It is shown until finished or skipped, and Host > Set up Yard opens it again.
 * Used by: the root layout (while no admin exists, and after sign-in until the wizard is finished).
 */
import { useEffect, useState } from 'react';
import { getHealth, type Health, type SetupStart } from '@/api';
import { firstOpenStep, WIZARD_STEPS, type WizardStepId } from '@/lib/wizardSteps';
import { useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';
import { FirstRunPicture } from '@/pictures/firstrun';
import { stageOf } from '@/pictures/firstrun/stage';
import { AuthShell } from '@frameer/shell/AuthShell';
import { AuthBrand } from '@frameer/shell/AuthParts';
import { AccountStep } from './AccountStep';
import { AppStep } from './AppStep';
import { BackupsStep } from './BackupsStep';
import { BringStep } from './BringStep';
import { DisksStep } from './DisksStep';
import { NameStep } from './NameStep';
import { ReachStep } from './ReachStep';
import { SetupCodeStep } from './SetupCodeStep';
import { BackContext } from './backContext';
import { useFirstAppColour, useUsableDisks } from './useFirstRunScene';
import { WizardSteps } from './WizardSteps';

/** The step after `id`, or null after the last one. */
function after(id: WizardStepId): WizardStepId | null {
  const index = WIZARD_STEPS.findIndex((step) => step.id === id);
  return WIZARD_STEPS[index + 1]?.id ?? null;
}

const STEP_KEY = 'yard-setup-step';

function rememberStep(id: WizardStepId | null) {
  try {
    if (id) sessionStorage.setItem(STEP_KEY, id);
    else sessionStorage.removeItem(STEP_KEY);
  } catch {
    // No storage: the step is only kept until the page is reloaded.
  }
}

/** The step the person was on before a reload; before an account exists only the first three can be, after it only the others. */
function storedStep(signedIn: boolean): WizardStepId | null {
  try {
    const id = sessionStorage.getItem(STEP_KEY);
    const known = WIZARD_STEPS.find((step) => step.id === id);
    if (!known) return null;
    const before = known.id === 'name' || known.id === 'code' || known.id === 'account';
    return before === signedIn ? null : known.id;
  } catch {
    return null;
  }
}

const SETUP_BRAND = <AuthBrand app="yard" name="Yard" />;

export function SetupWizard() {
  const signedIn = useAuthStore((s) => s.phase) === 'ready';
  const steps = useWizardStore((s) => s.steps);
  const mark = useWizardStore((s) => s.mark);
  const finish = useWizardStore((s) => s.finish);
  const [current, setCurrentStep] = useState<WizardStepId | null>(signedIn ? null : (storedStep(false) ?? 'name'));
  // The step is kept for a reload of the page.
  const setCurrent = (id: WizardStepId | null) => {
    rememberStep(id);
    setCurrentStep(id);
  };
  const [start, setStart] = useState<SetupStart | null>(null);
  const [applyError, setApplyError] = useState<string | null>(null);
  const [health, setHealth] = useState<Health | null>(null);

  useEffect(() => {
    let live = true;
    getHealth()
      .then((answer) => live && setHealth(answer))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [signedIn]);

  // Just signed in (or back after a reload): apply the name chosen before the account existed, then resume where the person stopped.
  useEffect(() => {
    if (!signedIn || current !== null) return;
    let live = true;
    void (async () => {
      const failure = await useWizardStore.getState().applyDraft();
      if (!live) return;
      setApplyError(failure);
      setCurrent(failure ? 'name' : (storedStep(true) ?? firstOpenStep(useWizardStore.getState().steps) ?? 'name'));
    })();
    return () => {
      live = false;
    };
  }, [signedIn, current]);

  const advance = (from: WizardStepId) => {
    const next = after(from);
    if (next) setCurrent(next);
    else {
      rememberStep(null);
      void finish();
    }
  };

  // The mark is saved before the next step (or the end) so a late answer never reopens the wizard on the first open step.
  const skip = (id: WizardStepId) => {
    void (async () => {
      if (signedIn && id !== 'account' && id !== 'code') await mark(id, 'skipped');
      advance(id);
    })();
  };

  // Back goes to the step before; the first step, and the account step before sign-in (it has its own Back), have none.
  const backTarget = (id: WizardStepId | null): WizardStepId | null => {
    if (!id || id === 'name' || id === 'code' || id === 'account') return null;
    const index = WIZARD_STEPS.findIndex((step) => step.id === id);
    const before = WIZARD_STEPS[index - 1]?.id ?? null;
    return before === 'account' || before === 'code' ? 'name' : before;
  };

// The account step has nothing to show once signed in (it was opened from the list): show the next one.
  const shown = signedIn && (current === 'account' || current === 'code') ? 'disks' : current;

  const finished = useWizardStore((st) => st.finished);
  const stage = stageOf({ step: shown, accountForm: start !== null, finished });
  const disks = useUsableDisks(stage === 'disks' || stage === 'reach' || stage === 'backups' || stage === 'app' || stage === 'done');
  const app = useFirstAppColour();

  const body = () => {
    switch (shown) {
      case null:
        return (
          <p role="status" className="text-[13.5px] text-[var(--ink-2)]">
            Getting your server ready…
          </p>
        );
      case 'name':
        return <NameStep signedIn={signedIn} applyError={applyError} onDone={() => advance('name')} onSkip={() => skip('name')} />;
      case 'code':
        if (signedIn) return null;
        return (
          <SetupCodeStep
            onStarted={(answer) => {
              setStart(answer);
              setCurrent('account');
            }}
          />
        );
      case 'account':
        // The account is the one step that cannot be skipped. Signed in, it is already done.
        if (signedIn) return null;
        return start ? (
          <AccountStep
            start={start}
            onBack={() => {
              setStart(null);
              setCurrent('code');
            }}
            onDone={() => undefined}
          />
        ) : (
          <SetupCodeStep onStarted={setStart} />
        );
      case 'disks':
        return <DisksStep onDone={() => advance('disks')} onSkip={() => skip('disks')} />;
      case 'bring':
        return <BringStep onDone={() => advance('bring')} onSkip={() => skip('bring')} />;
      case 'reach':
        return <ReachStep onDone={() => advance('reach')} onSkip={() => skip('reach')} />;
      case 'backups':
        return <BackupsStep onDone={() => advance('backups')} onSkip={() => skip('backups')} />;
      case 'app':
        return <AppStep onDone={() => advance('app')} onSkip={() => skip('app')} />;
    }
  };

  return (
    <AuthShell variant="card" wide bare title="Set up Yard" brand={SETUP_BRAND}>
      <FirstRunPicture stage={stage} disks={disks} app={app} />
      <WizardSteps current={shown} steps={steps} signedIn={signedIn} health={health} onGo={setCurrent} onSkipAll={() => {
          rememberStep(null);
          void finish();
        }} />
      <div className="flex min-w-0 flex-[999_1_520px] flex-col px-[30px] py-7">
        <BackContext.Provider value={backTarget(shown) ? () => setCurrent(backTarget(shown)) : null}>{body()}</BackContext.Provider>
      </div>
    </AuthShell>
  );
}
