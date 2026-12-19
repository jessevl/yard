/**
 * @file topApps.ts
 * @description Which apps the Overview lists: Yard's own apps, the ones that need a look (failed, unhealthy, restarting) first, then the busiest by CPU.
 * Used by: the Apps card and the phone's app list.
 */
import type { App } from '@/api';

const NEEDS_LOOK = new Set(['failed', 'unhealthy', 'restarting']);

export function topApps(apps: readonly App[], count: number): App[] {
  return apps
    .filter((app) => app.managed)
    .sort((a, b) => Number(NEEDS_LOOK.has(b.state)) - Number(NEEDS_LOOK.has(a.state)) || (b.usage?.cpuPercent ?? -1) - (a.usage?.cpuPercent ?? -1))
    .slice(0, count);
}
