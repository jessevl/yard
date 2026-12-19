/**
 * @file stage.ts
 * @description Which stage of the first-run picture the wizard is at: pure, so the mapping is tested without a canvas. Each stage includes the earlier ones; the yard grows with the steps.
 * Used by: features/firstrun/SetupWizard.tsx, pictures/firstrun/drawFirstRun.ts.
 */
import type { WizardStepId } from '@/lib/wizardSteps';

export type FirstRunStage = 'plot' | 'fence' | 'disks' | 'reach' | 'backups' | 'app' | 'done';

export const STAGES: readonly FirstRunStage[] = ['plot', 'fence', 'disks', 'reach', 'backups', 'app', 'done'];

/**
 * The stage for the wizard's current step. The name and the setup code (which is the account step before a code is accepted)
 * show the bare plot; the account form itself raises the fence. Signed in and still reading where to resume, the account is done.
 */
export function stageOf(o: { step: WizardStepId | null; accountForm: boolean; finished?: boolean }): FirstRunStage {
  if (o.finished) return 'done';
  switch (o.step) {
    case 'name':
    case 'code':
      return 'plot';
    case 'account':
      return o.accountForm ? 'fence' : 'plot';
    case null:
      return 'fence';
    case 'disks':
    case 'bring':
      // Bringing data in is about the same jars: the picture keeps the disks stage until the gate and road of Reaching Yard.
      return 'disks';
    case 'reach':
      return 'reach';
    case 'backups':
      return 'backups';
    case 'app':
      return 'app';
  }
}

/** How many stages the picture has reached, 0 for the bare plot. */
export function stageIndex(stage: FirstRunStage): number {
  return STAGES.indexOf(stage);
}
