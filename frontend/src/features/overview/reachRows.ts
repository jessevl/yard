/**
 * @file reachRows.ts
 * @description The three rows of the "Reaching your apps" card (at home, tailnet, public) from what the network and Tailscale APIs returned; nothing is invented, so no certificate dates.
 * Used by: ReachCard.
 */
import type { NetworkStatus, Route, TailscaleStatus } from '@/api';

export interface ReachRow {
  label: string;
  value: string;
  detail: string;
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
const more = (shown: number, total: number) => (total > shown ? ' · …' : '');

/** The three rows from what the APIs returned; a part that has not loaded says so. */
export function reachRows(routes: readonly Route[], status: NetworkStatus | null, tailscale: TailscaleStatus | null): ReachRow[] {
  const names = status?.names ?? [];
  let home: ReachRow;
  if (!status) home = { label: 'At home', value: 'Reading the proxy…', detail: '' };
  else if (!status.proxyRunning) home = { label: 'At home', value: 'Proxy not running', detail: status.error };
  else home = { label: 'At home', value: names.length ? plural(names.length, 'name', 'names') : 'No names yet', detail: names.slice(0, 3).join(' · ') + more(3, names.length) };

  let tailnet: ReachRow;
  if (!tailscale) tailnet = { label: 'Tailnet', value: 'Reading Tailscale…', detail: '' };
  else if (tailscale.state === 'Running') tailnet = { label: 'Tailnet', value: 'Tailscale connected', detail: tailscale.name };
  else if (tailscale.state === 'NeedsLogin') tailnet = { label: 'Tailnet', value: 'Waiting for sign-in', detail: 'Finish signing in to Tailscale' };
  else if (!tailscale.installed) tailnet = { label: 'Tailnet', value: 'Not set up', detail: '' };
  else tailnet = { label: 'Tailnet', value: 'Tailscale not connected', detail: '' };

  const open = routes.filter((route) => route.public);
  const publicRow: ReachRow = open.length
    ? { label: 'Public', value: `Through your router · ${plural(open.length, 'app', 'apps')}`, detail: open.slice(0, 2).map((route) => route.host).join(' · ') + more(2, open.length) }
    : { label: 'Public', value: 'None', detail: 'No route is open to the internet' };

  return [home, tailnet, publicRow];
}
