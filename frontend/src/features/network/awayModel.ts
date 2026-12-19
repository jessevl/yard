/**
 * @file awayModel.ts
 * @description The three stations of Away from home (install Tailscale, sign in, share this box) from Tailscale's status and the home domain's report: each is done, waiting for the person, or not started. "Share this box" is done once the tailnet's admin approved Yard's one-address route; Yard only ever offers this box's own address, never the network behind it.
 * Used by: AwayPage.
 */
import type { HomeDomainStatus, TailscaleStatus } from '@/api';
import { Globe, KeyRound, Server } from '@/icons/chrome';
import type { Station } from '@/ui/homedomain/stations';

export function isConnected(ts: Pick<TailscaleStatus, 'state'> | null): boolean {
  return ts?.state === 'Running';
}

export function awayStations(ts: TailscaleStatus | null, home: HomeDomainStatus | null): Station[] {
  const installed = Boolean(ts && ts.installed && ts.state !== 'NotInstalled');
  const connected = isConnected(ts);
  const domain = home?.configured ? home : null;
  const approved = connected && Boolean(domain?.tailscale.approved);
  const offered = Boolean(domain?.tailscale.advertised);
  return [
    { id: 'install', label: 'Install', icon: Server, state: installed ? 'done' : 'idle', sub: installed ? 'On this box' : 'One click' },
    { id: 'signin', label: 'Sign in', icon: KeyRound, state: connected ? 'done' : installed ? 'you' : 'idle', sub: connected ? (ts?.tailnet ? ts.tailnet : 'Your tailnet') : 'Your tailnet' },
    {
      id: 'share',
      label: 'Share this box',
      icon: Globe,
      state: approved ? 'done' : connected && domain && offered ? 'you' : connected && domain ? 'busy' : 'idle',
      sub: approved ? 'Approved' : connected && domain && offered ? 'Approve once' : domain ? 'After sign-in' : 'With a home domain',
    },
  ];
}
