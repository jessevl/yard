/**
 * @file hostUpdatesText.ts
 * @description Words and small calculations of the Host updates page: the schedule as the two facts of the Automatic tile, the packages grouped by kind, what else needs a restart besides the kernel, the next time a clock time comes round (for a one-off install), and the Docker update's steps in order with plain names.
 * Used by: the Host updates page, the install plan panel and the Docker update card.
 */
import type { DockerStep, HostPackage, HostUpdateSettings } from '@/api';
import { formatDateTime } from '@/lib/format';

export const DOCKER_STEPS: readonly { id: DockerStep; label: string }[] = [
  { id: 'planned', label: 'Noted which apps run' },
  { id: 'apps-stopped', label: 'Stopped the apps' },
  { id: 'unheld', label: 'Released the Docker packages' },
  { id: 'upgraded', label: 'Updated Docker' },
  { id: 'held', label: 'Held the packages again' },
  { id: 'engine-up', label: 'Docker is running' },
  { id: 'apps-started', label: 'Started the apps' },
  { id: 'verified', label: 'Checked every app is healthy' },
];

/** The index of the last finished step, -1 before the first. */
export function finishedSteps(step: DockerStep | ''): number {
  return DOCKER_STEPS.findIndex((s) => s.id === step);
}

/** The next moment the clock shows HH:MM, as RFC 3339 (the browser's zone; the server reads the instant). */
export function nextOccurrence(time: string, now: Date = new Date()): string {
  const [h, m] = time.split(':').map(Number);
  const at = new Date(now);
  at.setHours(h ?? 0, m ?? 0, 0, 0);
  if (at.getTime() <= now.getTime()) at.setDate(at.getDate() + 1);
  return at.toISOString();
}

export type InstallWhen = 'now' | 'once' | 'nightly';

/** Which choice the saved schedule stands for. */
export function whenOf(settings: HostUpdateSettings): InstallWhen {
  if (settings.schedule.at) return 'once';
  return settings.schedule.mode === 'nightly' ? 'nightly' : 'now';
}

/** "5:27.3.1-1~debian.12~bookworm" is long; the page shows what a person compares. */
export function shortVersion(version: string): string {
  return version.replace(/~.*$/, '');
}

/** The Automatic tile's two facts: when installs happen and whether the server restarts by itself. */
export function scheduleFacts(settings: HostUpdateSettings): { when: string; restarts: string } {
  const { schedule } = settings;
  // The words follow the switch: with automatic security updates on, "when you choose Install" is only true of the other updates.
  const manual = settings.unattended ? 'Security updates on their own, the rest when you choose Install' : 'When you choose Install';
  const when = schedule.at ? `Once, ${formatDateTime(schedule.at)}` : schedule.mode === 'nightly' ? `Every night at ${schedule.time}` : manual;
  return { when, restarts: settings.autoRestart ? 'When an update needs it' : 'Never on its own' };
}

/** The pending packages as two groups, security first; each keeps the server's order. */
export function groupPackages(packages: readonly HostPackage[]): { security: HostPackage[]; regular: HostPackage[] } {
  return { security: packages.filter((p) => p.security), regular: packages.filter((p) => !p.security) };
}

/** The archive a group comes from ("noble-security"), when every package names the same one. */
export function groupOrigin(packages: readonly HostPackage[]): string {
  const first = packages[0]?.origins[0] ?? '';
  return first && packages.every((p) => p.origins[0] === first) ? first : '';
}

/** What needs the restart besides the new kernel: the reasons that are not the kernel image or the generic "system". */
export function otherReasons(reasons: readonly string[]): string[] {
  return reasons.filter((r) => !r.startsWith('linux-image-') && r !== 'system');
}

/** The version a person knows the engine by: "27.3.1" from "5:27.3.1-1~debian.12~bookworm" (no epoch, no packaging revision). */
export function engineVersion(version: string): string {
  return shortVersion(version).replace(/^\d+:/, '').replace(/-\d+(\.\d+)*$/, '');
}
