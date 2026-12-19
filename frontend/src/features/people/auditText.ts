/**
 * @file auditText.ts
 * @description The words of the audit log: who did it, the detail as lines, and the areas the filter offers (the part of an action before its first dot).
 * Used by: the Audit log page and its panel.
 */
import type { AuditEntry } from '@/api';

export function who(entry: AuditEntry): string {
  if (entry.actorName) return entry.actorName;
  if (entry.actor.startsWith('user:')) return 'A removed admin';
  if (entry.actor === 'anonymous') return 'Someone not signed in';
  return entry.actor === 'system' || entry.actor === 'setup' ? `Yard (${entry.actor})` : entry.actor;
}

/** The detail as key and value lines, leaving out the empty ones. */
export function detailLines(detail: unknown): { key: string; value: string }[] {
  if (detail === null || typeof detail !== 'object') return [];
  return Object.entries(detail as Record<string, unknown>)
    .filter(([, value]) => value !== '' && value !== null && value !== undefined && value !== false)
    .map(([key, value]) => ({ key, value: typeof value === 'object' ? JSON.stringify(value) : String(value) }));
}

export function detailText(detail: unknown): string {
  return detailLines(detail)
    .map(({ key, value }) => `${key}: ${value}`)
    .join(' · ');
}

/** The areas the backend writes, as the filter names them. */
export const AUDIT_AREAS: readonly { value: string; label: string }[] = [
  { value: 'auth', label: 'Sign-in' },
  { value: 'people', label: 'People' },
  { value: 'apps', label: 'Apps' },
  { value: 'disks', label: 'Disks' },
  { value: 'diskshare', label: 'Shares' },
  { value: 'route', label: 'Routes' },
  { value: 'network', label: 'Network' },
  { value: 'host', label: 'Server' },
  { value: 'alerts', label: 'Alerts' },
  { value: 'settings', label: 'Settings' },
  { value: 'yard', label: 'Yard updates' },
];
