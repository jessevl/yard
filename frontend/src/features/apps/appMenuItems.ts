/**
 * @file appMenuItems.ts
 * @description The items of an app row's "…" menu, by the app's state: Open, Start (stopped) or Restart and Stop, Recreate (apps Yard manages), Shell (off when nothing runs), Logs and a red Remove… (apps Yard manages). Pure, so the choice is tested.
 * Used by: AppRowMenu.
 */
import type { App } from '@/api';
import { useJobsStore } from '@/stores/jobsStore';
import type { RowMenuItem } from '@/ui/RowMenu';

export function appMenuItems(app: App, go: (href: string) => void, onShell: () => void, onRemove: () => void): RowMenuItem[] {
  const run = (action: 'start' | 'stop' | 'restart' | 'recreate') => () => void useJobsStore.getState().runAction(app.slug, action);
  const running = app.containers.some((c) => c.condition !== 'stopped');
  const shellable = app.containers.some((c) => c.state === 'running');
  const items: RowMenuItem[] = [{ label: 'Open', onSelect: () => go(`/apps/${app.slug}`) }];
  if (app.state === 'stopped' || !running) items.push({ label: 'Start', onSelect: run('start') });
  else items.push({ label: 'Restart', onSelect: run('restart') }, { label: 'Stop', onSelect: run('stop') });
  if (app.managed) items.push({ label: 'Recreate', onSelect: run('recreate') });
  items.push({ label: 'Shell', disabled: !shellable, onSelect: onShell }, { label: 'Logs', onSelect: () => go(`/logs?app=${encodeURIComponent(app.slug)}`) });
  if (app.managed) items.push({ label: 'Remove…', danger: true, onSelect: onRemove });
  return items;
}
