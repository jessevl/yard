/**
 * @file HostSetupPage.tsx
 * @description Host > Set up Yard: where the first-run wizard lives once it is finished or skipped. It lists the steps with what was done and what was skipped, and opens the wizard again at the first step still to do.
 * Used by: the /host/setup route.
 */
import { useEffect } from 'react';
import type { StepId, StepStatus } from '@/api';
import { WIZARD_STEPS } from '@/lib/wizardSteps';
import { useWizardStore } from '@/stores/wizardStore';
import { Card, CardHeader } from '@/ui/Card';
import { CORAL_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { StatusChip } from '@/ui/StatusChip';
import type { Status } from '@/ui/status';

const STATUS: Record<StepStatus, Status> = {
  done: { tone: 'ok', icon: 'check', label: 'Done' },
  skipped: { tone: 'neutral', icon: 'stop', label: 'Skipped' },
  todo: { tone: 'warn', icon: 'alert', label: 'Not done yet' },
};

export function HostSetupPage() {
  const steps = useWizardStore((s) => s.steps);
  const error = useWizardStore((s) => s.error);
  const reopen = useWizardStore((s) => s.reopen);

  useEffect(() => {
    void useWizardStore.getState().load();
  }, []);

  return (
    <Page label="Set up Yard" testId="host-setup">
      <PageHeader title="Set up Yard" sub="The first-run guide. Steps you skipped stay here until you do them." />
      <ErrorLine message={error} />
      <Card label="Setup steps">
        <CardHeader title="Steps" />
        <ul className="flex flex-col divide-y divide-[var(--line)]">
          {WIZARD_STEPS.map((step) => (
            <li key={step.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
              <span className="flex min-w-0 flex-col">
                <b className="text-sm font-[550] text-[var(--ink)]">{step.title}</b>
                <span className="text-[12.5px] text-[var(--ink-2)]">{step.detail}</span>
              </span>
              <StatusChip status={step.id === 'account' || step.id === 'code' ? STATUS.done : STATUS[steps[step.id as StepId] ?? 'todo']} />
            </li>
          ))}
        </ul>
        <div>
          <button type="button" className={CORAL_BUTTON} onClick={() => void reopen()}>
            Open the setup guide
          </button>
        </div>
      </Card>
    </Page>
  );
}
