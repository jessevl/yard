/**
 * @file bulkTargets.ts
 * @description Which of the ticked apps a bulk action applies to: Start the ones not running, Stop and Restart the running ones, Update those Yard manages that have a newer image. Pure, so the choice is tested.
 * Used by: BulkBar.
 */
import type { App, AppAction } from '@/api';

export type Bulk = AppAction | 'update';

const isRunning = (app: App) => app.containers.some((c) => c.condition !== 'stopped') && app.state !== 'stopped';

/** The ticked apps an action applies to. */
export function bulkTargets(apps: readonly App[], action: Bulk): App[] {
  switch (action) {
    case 'start':
      return apps.filter((a) => !isRunning(a));
    case 'stop':
    case 'restart':
      return apps.filter(isRunning);
    case 'update':
      return apps.filter((a) => a.managed && a.updateAvailable);
    default:
      return [];
  }
}

