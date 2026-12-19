/**
 * @file updatesAlert.ts
 * @description Security updates that wait on the server as one line of the Overview's attention strip. The alert rule for waiting updates holds back a day (the server installs them by itself), so the Overview says it from the stored host updates until that alert exists.
 * Used by: OverviewPage.
 */
import type { Alert, HostUpdates } from '@/api';

export function waitingUpdatesAlert(updates: HostUpdates | null, alerts: readonly Alert[]): Alert[] {
  const n = updates?.counts.security ?? 0;
  if (!updates || n === 0 || alerts.some((a) => a.rule === 'host_updates')) return [];
  return [
    {
      id: 'host-updates-security',
      rule: 'host_updates',
      key: 'host-updates:security',
      level: 'watch',
      title: `${n} security ${n === 1 ? 'update is' : 'updates are'} waiting for the server`,
      detail: updates.unattended.enabled ? 'The server installs them by itself.' : 'Install them from Host.',
      link: '/host',
      opened: '',
      resolved: '',
      notified: '',
      acked: '',
      ackedBy: '',
    },
  ];
}
