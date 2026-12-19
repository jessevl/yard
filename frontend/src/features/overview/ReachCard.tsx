/**
 * @file ReachCard.tsx
 * @description "Reaching your apps": three rows for how apps are reached: at home (the .local names and the proxy), over the tailnet (Tailscale state and this machine's ts.net name) and public (how many public routes). Each row starts with its way in as a small picture, greyed when that way is off; the public one carries the light of its certificates. It shows only what the network and Tailscale APIs report.
 * Used by: OverviewPage.
 */
import { useEffect } from 'react';
import type { NetworkStatus, Route, TailscaleStatus } from '@/api';
import { useNow } from '@/lib/useNow';
import { WayPicture } from '@/pictures/network';
import { waysModel, type WayName } from '@/pictures/network/model';
import { useNetworkStore } from '@/stores/networkStore';
import { Card, CardHeader } from '@/ui/Card';
import { EmptyState } from '@frameer/components/ui/EmptyState';

import { reachRows } from './reachRows';

interface ReachCardProps {
  routes: readonly Route[];
  status: NetworkStatus | null;
  tailscale: TailscaleStatus | null;
  loaded: boolean;
  error: string | null;
}

const WAYS: readonly WayName[] = ['home', 'tailnet', 'public'];

export function ReachCard({ routes, status, tailscale, loaded, error }: ReachCardProps) {
  const certificates = useNetworkStore((s) => s.certificates);
  const loadCertificates = useNetworkStore((s) => s.loadCertificates);
  useEffect(() => {
    void loadCertificates();
  }, [loadCertificates]);
  const now = useNow();
  const ways = waysModel({ status, tailscale, routes, certificates, now });
  return (
    <Card label="Reaching your apps">
      <CardHeader title="Reaching your apps" link={{ href: '/network', label: 'Network' }} />
      {!loaded ? (
        <EmptyState kind="shared" size="compact">
          Reading the network…
        </EmptyState>
      ) : error ? (
        <EmptyState kind="shared" size="compact">
          {error}
        </EmptyState>
      ) : (
        <ul className="flex flex-col">
          {reachRows(routes, status, tailscale).map((row, index) => (
            <li key={row.label} className={`flex items-center gap-3 py-2 text-[13.5px] ${index ? 'border-t border-[var(--line)]' : ''}`}>
              <WayPicture way={WAYS[index] ?? 'home'} model={ways} />
              <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3 gap-y-0.5">
                <span className="w-20 flex-shrink-0 text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">{row.label}</span>
                <span className="font-[550] text-[var(--ink)]">{row.value}</span>
                {row.detail ? <span className="min-w-0 truncate text-xs text-[var(--ink-2)]">{row.detail}</span> : null}
              </div>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
