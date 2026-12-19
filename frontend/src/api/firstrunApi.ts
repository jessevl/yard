/**
 * @file firstrunApi.ts
 * @description The first-run wizard's server side: the server's name and time zone, and the wizard's progress (contract: docs/api/firstrun.md).
 * Used by: the wizard store and the name step, through `@/api`.
 */
import { pb } from './client';

export interface Identity {
  hostname: string;
  prettyName: string;
  timezone: string;
}

interface IdentityView extends Identity {
  timezones: string[];
}

export type StepStatus = 'todo' | 'done' | 'skipped';

/** The steps the server keeps; the account step is done as soon as an admin exists. */
export type StepId = 'name' | 'disks' | 'bring' | 'reach' | 'backups' | 'app';

interface WizardState {
  finished: boolean;
  steps: Record<StepId, StepStatus>;
}

const BASE = '/api/yard';

export async function getIdentity(): Promise<IdentityView> {
  return pb.send<IdentityView>(`${BASE}/host/identity`, { method: 'GET' });
}

/** Saves what differs; `warning` says the host took the change but Yard's .local name or the proxy did not follow yet. */
export async function saveIdentity(identity: Partial<Identity>): Promise<{ identity: IdentityView; warning?: string }> {
  return pb.send<{ identity: IdentityView; warning?: string }>(`${BASE}/host/identity`, { method: 'PUT', body: identity });
}

export async function getWizard(): Promise<WizardState> {
  return pb.send<WizardState>(`${BASE}/wizard`, { method: 'GET' });
}

export async function patchWizard(update: { steps?: Partial<Record<StepId, StepStatus>>; finished?: boolean }): Promise<WizardState> {
  return pb.send<WizardState>(`${BASE}/wizard`, { method: 'PATCH', body: update });
}
