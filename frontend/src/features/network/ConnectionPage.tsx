/**
 * @file ConnectionPage.tsx
 * @description Connection (read only): how this box is connected as a short chain (box, router, internet) with the DHCP reminder to reserve its address, the other interfaces folded under one line, and the ports that listen grouped by purpose. Only an app's own port open to the whole network (no HTTPS, no Yard sign-in) is flagged, with what to do; everything else is calm. A row opens in the side panel (?open=nic:<name> or port:<protocol>:<address>:<port>). Yard does not change addresses.
 * Used by: NetworkPage.
 */
import { useEffect } from 'react';
import type { HostNetwork, ListeningPort, NetInterface } from '@/api';
import { Globe, Server } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { formatLinkSpeed } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { PanelContent } from '@frameer/shell/StageParts';
import { useHostNetworkStore } from '@/stores/hostNetworkStore';
import { useNetworkStore } from '@/stores/networkStore';
import { ErrorLine } from '@/ui/Page';
import { More } from '@/ui/homedomain/More';
import { InterfacePanel, PortPanel } from './InterfacePanels';
import { nicKey, portKey } from './interfaceKeys';
import { PortsCard } from './PortsCard';

const KIND: Record<NetInterface['kind'], string> = { ethernet: 'Ethernet', wifi: 'Wi-Fi', bridge: 'Bridge', tailscale: 'Tailscale', loopback: 'Loopback' };
const CARD = 'flex flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4';

function Node({ icon, title, sub }: { icon: React.ReactNode; title: string; sub: string }) {
  return (
    <div className="flex min-w-0 flex-col items-center gap-1 text-center">
      <span aria-hidden="true" className="grid h-11 w-11 place-items-center rounded-[13px] bg-[var(--paper-2)] text-[var(--ink-2)]">
        {icon}
      </span>
      <b className="text-[13.5px] font-[650] text-[var(--ink)]">{title}</b>
      <span className="whitespace-nowrap font-mono text-[11px] text-[var(--ink-2)]">{sub}</span>
    </div>
  );
}

function Wire({ label }: { label: string }) {
  return (
    <div className="mt-[22px] flex min-w-[28px] flex-1 flex-col items-center gap-1">
      <span aria-hidden="true" className="h-[3px] w-full rounded-full bg-[var(--line-2)]" />
      <span className="text-center text-[11.5px] text-[var(--ink-2)]">{label}</span>
    </div>
  );
}

const addressOf = (nic: NetInterface | undefined) => (nic?.addresses.find((a) => !a.includes(':')) ?? nic?.addresses[0] ?? '').split('/')[0] ?? '';

/** The main interface: the one with the default route, else the first ethernet one. */
function mainNic(network: HostNetwork): NetInterface | undefined {
  return network.interfaces.find((n) => n.default) ?? network.interfaces.find((n) => n.kind === 'ethernet');
}

function Chain({ network }: { network: HostNetwork }) {
  const nic = mainNic(network);
  const route = network.defaultRoutes.find((r) => r.family === 'ipv4') ?? network.defaultRoutes[0];
  const ip = addressOf(nic);
  const dnsIsRouter = Boolean(route && network.dns.includes(route.gateway));
  const dhcp = nic?.config?.method === 'dhcp';
  const domain = useNetworkStore((s) => s.status?.homeDomain);
  return (
    <section aria-label="This box and its connection" className={CARD}>
      <div className="flex items-start gap-1" role="img" aria-label={`This box ${ip}, router ${route?.gateway ?? 'unknown'}, internet`}>
        <Node icon={<Server className="h-5 w-5" />} title="This box" sub={ip || 'no address'} />
        <Wire label={nic ? `${KIND[nic.kind]}${nic.speedMbps > 0 ? ` ${formatLinkSpeed(nic.speedMbps)}` : ''}` : 'No link'} />
        <Node icon={<LineIcon name="share" size={20} />} title="Router" sub={route?.gateway ?? 'none'} />
        <Wire label={dnsIsRouter ? 'DNS too' : 'Default route'} />
        <Node icon={<Globe className="h-5 w-5" />} title="Internet" sub={route ? 'via router' : 'no route'} />
      </div>
      {dhcp && ip ? (
        <div className="flex items-start gap-3 rounded-2xl p-3.5" style={{ background: 'var(--hue-blue-fill)', color: 'var(--hue-blue-ink)' }} data-testid="dhcp-note">
          <LineIcon name="info" size={18} className="mt-0.5 flex-shrink-0" />
          <div>
            <h4 className="text-[14px] font-[650]">The router hands this address out (DHCP)</h4>
            <p className="text-[13px]">
              Reserve {ip} for this box in your router{domain ? `, so ${domain} keeps pointing here` : ''}.
            </p>
          </div>
        </div>
      ) : null}
    </section>
  );
}

function Others({ network, open, onOpen }: { network: HostNetwork; open: string | null; onOpen: (key: string) => void }) {
  const main = mainNic(network);
  const others = network.interfaces.filter((n) => n !== main && n.kind !== 'loopback');
  if (others.length === 0) return null;
  const summary = others.map((n) => `${n.kind === 'ethernet' || n.kind === 'bridge' ? n.name : KIND[n.kind]}${n.state === 'up' ? '' : ' (off)'}`);
  return (
    <More title={`Other interfaces: ${summary.join(', ')}`} open={open?.startsWith('nic:')}>
      <ul className="flex flex-col gap-1" aria-label="Other interfaces">
        {others.map((n) => (
          <li key={n.name}>
            <button type="button" aria-pressed={open === nicKey(n)} onClick={() => onOpen(nicKey(n))} className="flex w-full flex-wrap items-baseline gap-x-3 rounded-xl px-2 py-1.5 text-left text-[13px] hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
              <b className="font-mono text-[12.5px] font-semibold text-[var(--ink)]">{n.name}</b>
              <span className="text-[var(--ink-2)]">{KIND[n.kind]}, {n.state === 'up' ? 'up' : 'down'}</span>
              <span className="font-mono text-[12px] text-[var(--ink-2)]">{n.addresses.join(' · ')}</span>
            </button>
          </li>
        ))}
      </ul>
    </More>
  );
}

export function ConnectionPage() {
  const { network, ports, error, load } = useHostNetworkStore();
  const { id: open, select } = useSelectedRow();
  const loadRoutes = useNetworkStore((s) => s.load);
  const openNic = open ? network?.interfaces.find((nic) => nicKey(nic) === open) : undefined;
  const openPort: ListeningPort | undefined = open ? ports?.find((port) => portKey(port) === open) : undefined;
  useEffect(() => {
    void load();
    void loadRoutes();
  }, [load, loadRoutes]);

  return (
    <div className="flex max-w-[860px] flex-col gap-3">
      <ErrorLine message={error} />
      {!network ? error ? null : <p className="text-[13px] text-[var(--ink-2)]">Reading the connection…</p> : (
        <>
          <Chain network={network} />
          <Others network={network} open={open} onOpen={select} />
        </>
      )}
      {!ports ? error ? null : <p className="text-[13px] text-[var(--ink-2)]">Reading the ports…</p> : <PortsCard ports={ports} open={open} onOpen={select} />}
      {openNic ? (
        <PanelContent title={openNic.name}>
          <InterfacePanel nic={openNic} />
        </PanelContent>
      ) : null}
      {openPort ? (
        <PanelContent title={`Port ${openPort.port}/${openPort.protocol}`}>
          <PortPanel port={openPort} />
        </PanelContent>
      ) : null}
    </div>
  );
}
