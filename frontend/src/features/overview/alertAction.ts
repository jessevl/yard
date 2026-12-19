/**
 * @file alertAction.ts
 * @description Where an alert's own action on the Overview leads and what it is called: the logs of a failing container, the disk for a disk, else Review on the alert's link.
 * Used by: AttentionStrip.
 */
import type { Alert } from '@/api';
import { linkHref as alertHref } from '@/lib/links';

/** Where an alert's own action leads and what it is called. Without a better target it is Review on the alert's link. */
export function alertAction(alert: Alert): { href: string; label: string } {
  const app = /^\/apps\/([^/]+)$/.exec(alert.link)?.[1];
  if (alert.rule === 'container_unhealthy' && app) return { href: `/logs?app=${encodeURIComponent(app)}`, label: 'Open logs' };
  if (alert.link === '/storage' || alert.link.startsWith('/storage?')) return { href: alert.link, label: 'See the disk' };
  if (alert.rule === 'backup_failed') return { href: '/backups', label: 'Fix the backup' };
  if (alert.rule === 'backup_missed') return { href: '/backups', label: 'See the backup' };
  if (alert.rule === 'host_updates') return { href: alertHref(alert.link), label: 'See updates' };
  if (alert.rule === 'app_waiting') return { href: alertHref(alert.link), label: 'See the app' };
  if (alert.rule === 'memory_pressure') return { href: alertHref(alert.link), label: 'See memory' };
  return { href: alertHref(alert.link), label: 'Review' };
}
