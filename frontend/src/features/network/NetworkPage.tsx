/**
 * @file NetworkPage.tsx
 * @description The Network screens, one page per pane entry in this order: Addresses, Routes, Away from home, From the internet and Connection. Connection is read only (interfaces, DNS, routes and the ports in use); Firewall arrives later and is not listed. Public access is ports 80 and 443 forwarded on the router, not a tunnel. The pane replaces the tab strip, so each page has its own address.
 * Used by: the /network, /network/addresses, /network/away, /network/internet and /network/connection routes.
 */
import { useEffect } from 'react';
import { useNetworkStore } from '@/stores/networkStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { CORAL_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { AddressesPage } from './AddressesPage';
import { AwayPage } from './AwayPage';
import { ConnectionPage } from './ConnectionPage';
import { InternetPage } from './InternetPage';
import { RoutesTab } from './RoutesTab';

export type TabId = 'routes' | 'addresses' | 'away' | 'internet' | 'connection';

const HEADERS: Record<TabId, { title: string; sub: string }> = {
  addresses: { title: 'Addresses', sub: 'What you type to open Yard and your apps.' },
  routes: { title: 'Routes', sub: 'Each app’s address. All work at home and away. You choose who can open each, and which are on the internet.' },
  away: { title: 'Away from home', sub: 'Your apps on your phone and laptop, anywhere.' },
  internet: { title: 'From the internet', sub: 'For people outside your home and tailnet. Your home domain doesn’t need any of this.' },
  connection: { title: 'Connection', sub: 'How this box is connected, and what listens on it. Yard only reads this.' },
};

export function NetworkPage({ tab = 'routes' }: { tab?: TabId }) {
  const { loaded, error, load } = useNetworkStore();
  const { select } = useSelectedRow();
  const loadTailscale = useTailscaleStore((s) => s.load);

  useEffect(() => {
    void load();
    void loadTailscale();
  }, [load, loadTailscale]);

  const { title, sub } = HEADERS[tab];
  return (
    <Page testId="network-page">
      <PageHeader
        title={title}
        sub={sub}
        actions={
          tab === 'routes' ? (
            <button type="button" onClick={() => select('new')} className={CORAL_BUTTON}>
              New route
            </button>
          ) : undefined
        }
      />
      <ErrorLine message={error} />
      <div className="flex flex-col gap-4">
        {tab === 'routes' ? loaded ? <RoutesTab /> : <p className="text-[13px] text-[var(--ink-2)]">Reading routes…</p> : null}
        {tab === 'addresses' ? <AddressesPage /> : null}
        {tab === 'away' ? <AwayPage /> : null}
        {tab === 'internet' ? <InternetPage /> : null}
        {tab === 'connection' ? <ConnectionPage /> : null}
      </div>
    </Page>
  );
}
