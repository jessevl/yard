/**
 * @file wizardSteps.ts
 * @description The first-run wizard's steps and the small pure rules around them: the order, which step to resume at, what the host name for a typed server name is, and the time zones the browser knows (used before an admin exists, when the server cannot be asked yet).
 * Used by: the wizard store and the wizard screens.
 */
import type { StepId, StepStatus } from '@/api';

export type WizardStepId = 'name' | 'code' | 'account' | StepId;

export interface WizardStepDef {
  id: WizardStepId;
  title: string;
  detail: string;
  /** Every step but the setup code and the account can be skipped and done later. */
  skippable: boolean;
}

export const WIZARD_STEPS: readonly WizardStepDef[] = [
  { id: 'name', title: 'Name and time zone', detail: 'What this server is called', skippable: true },
  { id: 'code', title: 'Setup code', detail: 'Proves it is your server', skippable: false },
  { id: 'account', title: 'Your account', detail: 'Name, password and 2FA', skippable: false },
  { id: 'disks', title: 'Disks', detail: 'Where your data lives', skippable: true },
  { id: 'bring', title: 'Bring data in', detail: 'Copy files from a disk', skippable: true },
  { id: 'reach', title: 'Reaching Yard', detail: 'Home domain or local names, Tailscale', skippable: true },
  { id: 'backups', title: 'Backups', detail: 'Optional, can wait', skippable: true },
  { id: 'app', title: 'Your apps', detail: 'Harbour, Drift, Lighthouse, Reel', skippable: true },
];

/** The step to show after sign-in: the first one still to do, or null when every step was dealt with. */
export function firstOpenStep(steps: Readonly<Record<StepId, StepStatus>>): StepId | null {
  for (const step of WIZARD_STEPS) {
    if (step.id === 'account' || step.id === 'code') continue;
    if (steps[step.id] === 'todo') return step.id;
  }
  return null;
}

/** A DNS-safe host name for a typed server name: "Jelle's Orchard" becomes "jelles-orchard". */
export function hostnameFor(name: string): string {
  const slug = name
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/['’]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
    .replace(/-+$/, '');
  return slug;
}

/** Whether a host name is one DNS label, as the server checks it. */
export function validHostname(name: string): boolean {
  return /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(name);
}

/** The time zones this browser knows, with its own zone first and UTC always present. */
export function browserTimezones(): { zones: string[]; own: string } {
  const own = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  const known = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  const zones = Array.from(new Set([own, ...known, 'UTC']));
  return { zones, own };
}

/** What a finished step shows: the name and the time zone's city ("orchard · Amsterdam"), the account ("jelle, with 2FA"). */
export interface DoneContext {
  hostname: string;
  timezone: string;
  /** The signed-in admin's Linux name; setup always enrols an authenticator, hence "with 2FA". */
  user: string;
}

/** What the nav says under a finished step instead of its description; null keeps the description. */
export function doneDetail(id: WizardStepId, ctx: DoneContext): string | null {
  if (id === 'name' && ctx.hostname) {
    const city = ctx.timezone.split('/').pop()?.replace(/_/g, ' ') ?? '';
    return city && ctx.timezone !== 'UTC' ? `${ctx.hostname} · ${city}` : ctx.hostname;
  }
  if (id === 'account' && ctx.user) return `${ctx.user}, with 2FA`;
  return null;
}

/** The nav's footer: "Yard 0.1 · running as the yard container on Docker 28.4, Ubuntu 24.04". The Docker and OS versions come only once signed in: the server sends them to a signed-in request only. */
export function footerText(health: { version: string; docker?: string; os?: string }, signedIn: boolean): string {
  const yard = `Yard ${health.version}`;
  if (!signedIn || !health.docker) return yard;
  return `${yard} · running as the yard container on Docker ${health.docker}${health.os ? `, ${health.os}` : ''}`;
}
