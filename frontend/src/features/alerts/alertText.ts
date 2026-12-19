/**
 * @file alertText.ts
 * @description Words for the alert rules: a rule's plain name from its key, and the label, unit and help of each threshold it accepts. The ranges mirror what the backend validates (backend/internal/alerts/rules.go), so a bad number is caught before the request.
 * Used by: the alert panel, the rule panel and the Alerts page.
 */

const RULE_NAMES: Record<string, string> = {
  container_unhealthy: 'A container is unhealthy or keeps restarting',
  disk_usage: 'A disk is filling up',
  memory_pressure: 'Memory is under pressure',
  smart_health: 'A disk reports SMART trouble',
  host_updates: 'Updates or a restart are waiting',
  app_waiting: 'An app waits for a disk',
  backup_failed: 'A backup failed',
  backup_missed: 'A backup did not run on time',
};

const RULE_HELP: Record<string, string> = {
  app_waiting: 'Alerts when an app cannot start because its disk is not ready.',
  backup_failed: 'Alerts as soon as a backup run fails, and says what to check.',
  backup_missed: 'Alerts when a scheduled backup has not started a while after its time.',
};

/** A length of time in the words a person uses: "90 s", "45 min", "6 hours", "1 day". */
export function durationWords(seconds: number): string {
  if (seconds < 120) return `${seconds} s`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 120) return `${minutes} min`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} ${hours === 1 ? 'hour' : 'hours'}`;
  const days = Math.round(hours / 24);
  return `${days} ${days === 1 ? 'day' : 'days'}`;
}

/** One plain line for a rule that has no numbers to show in the list; empty when there is none. */
export function ruleHelp(key: string): string {
  return RULE_HELP[key] ?? '';
}

/** The rule's name for a person; an unknown key (a rule from a newer Yard) shows as it is. */
export function ruleName(key: string): string {
  return RULE_NAMES[key] ?? (key || 'Unknown rule');
}

export interface ThresholdInfo {
  label: string;
  help: string;
  min: number;
  max: number;
}

export const THRESHOLDS: Record<string, ThresholdInfo> = {
  watchPercent: { label: 'Watch at (% used)', help: 'The alert opens as Watch when a disk is this full.', min: 1, max: 100 },
  failedPercent: { label: 'Failed at (% used)', help: 'The alert becomes Failed at this level. It must be above the watch level.', min: 1, max: 100 },
  psiSomePercent: { label: 'Memory stall (% of time)', help: 'Share of time processes wait for memory.', min: 1, max: 100 },
  availablePercent: { label: 'Memory available (% or less)', help: 'Alert when this much or less is free.', min: 0, max: 100 },
};

export function thresholdInfo(name: string): ThresholdInfo {
  return THRESHOLDS[name] ?? { label: name, help: '', min: 0, max: 100 };
}

/** A short summary of a rule's numbers for a list row. */
export function ruleSummary(thresholds: Record<string, number>, forSeconds: number): string {
  const parts = Object.entries(thresholds).map(([name, value]) => `${thresholdInfo(name).label.split(' (')[0]} ${value}%`);
  if (forSeconds > 0) parts.push(`for ${durationWords(forSeconds)}`);
  return parts.join(' · ');
}

/** A message for the first threshold or duration that is out of range, or null. */
export function validateRule(thresholds: Record<string, number>, forMinutes: number): string | null {
  for (const [name, value] of Object.entries(thresholds)) {
    const info = thresholdInfo(name);
    if (!Number.isFinite(value) || value < info.min || value > info.max) return `${info.label.split(' (')[0]} must be ${info.min} to ${info.max}.`;
  }
  const { watchPercent, failedPercent } = thresholds;
  if (watchPercent !== undefined && failedPercent !== undefined && watchPercent >= failedPercent) return 'The watch level must be below the failed level.';
  if (!Number.isFinite(forMinutes) || forMinutes < 0 || forMinutes > 1440) return 'The duration must be 0 to 1440 minutes.';
  return null;
}
