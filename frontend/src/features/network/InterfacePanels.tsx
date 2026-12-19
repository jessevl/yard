/**
 * @file InterfacePanels.tsx
 * @description The side panels of the Interfaces page (read only): one network interface with its addresses, link and how the host configures it, and one listening port with its owner and who can reach it, linking to the app that owns it. Yard changes no address here and the panels say so.
 * Used by: ConnectionPage, through the shell's side panel slot.
 */
import type { ListeningPort, NetInterface } from '@/api';
import { Check, Globe, Lock, Terminal } from '@/icons/chrome';
import { formatLinkSpeed } from '@/lib/format';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';
import { AppLink } from '@frameer/shell/AppLink';

const KIND: Record<NetInterface['kind'], string> = { ethernet: 'Ethernet', wifi: 'Wi-Fi', bridge: 'Bridge', tailscale: 'Tailscale', loopback: 'Loopback' };
const MONO = 'font-mono text-xs';

export function InterfacePanel({ nic }: { nic: NetInterface }) {
  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="nic-panel">
      <PanelSection title="Link">
        <Property icon={Globe} label="Kind">
          {KIND[nic.kind]}
        </Property>
        <Property icon={Check} label="Status">
          <StatusChip status={nic.state === 'up' ? { tone: 'ok', icon: 'check', label: 'Up' } : { tone: 'neutral', icon: 'stop', label: 'Down' }} />
        </Property>
        <Property icon={Terminal} label="MAC address">
          <span className={MONO}>{nic.mac || 'none'}</span>
        </Property>
        <Property icon={Terminal} label="Speed">
          {nic.speedMbps > 0 ? formatLinkSpeed(nic.speedMbps) : 'Not reported'}
        </Property>
        <Property icon={Terminal} label="MTU">
          {nic.mtu}
        </Property>
      </PanelSection>
      <PanelSection title="Addresses">
        {nic.addresses.length > 0 ? (
          nic.addresses.map((address) => (
            <Property key={address} icon={Globe} label={address.includes(':') ? 'IPv6' : 'IPv4'}>
              <span className={MONO}>{address}</span>
            </Property>
          ))
        ) : (
          <PanelNote>No address.</PanelNote>
        )}
        {nic.default ? <PanelNote>The default route of this server leaves through this interface.</PanelNote> : null}
      </PanelSection>
      <PanelSection title="How the host sets it up">
        {nic.config ? (
          <>
            <Property icon={Terminal} label="Method">
              {nic.config.method === 'dhcp' ? 'Automatic (DHCP)' : nic.config.method === 'static' ? 'Fixed address' : nic.config.method === 'mixed' ? 'Mixed' : 'Unknown'}
            </Property>
            <Property icon={Terminal} label="Managed by">
              {nic.config.source}
            </Property>
            {nic.config.file ? (
              <Property icon={Terminal} label="File">
                <span className={MONO}>{nic.config.file}</span>
              </Property>
            ) : null}
            {nic.config.gateway ? (
              <Property icon={Terminal} label="Gateway">
                <span className={MONO}>{nic.config.gateway}</span>
              </Property>
            ) : null}
            {nic.config.dns.length > 0 ? (
              <Property icon={Terminal} label="DNS">
                <span className={MONO}>{nic.config.dns.join(', ')}</span>
              </Property>
            ) : null}
          </>
        ) : (
          <PanelNote>The host does not configure this interface with a tool Yard knows.</PanelNote>
        )}
      </PanelSection>
      <PanelNote>Yard shows how this server is connected but does not change addresses; use the server’s own network settings for that.</PanelNote>
    </div>
  );
}

export function PortPanel({ port }: { port: ListeningPort }) {
  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="port-panel">
      <PanelSection title="Port">
        <Property icon={Terminal} label="Port">
          <span className={MONO}>
            {port.port}/{port.protocol}
          </span>
        </Property>
        <Property icon={Globe} label="Address">
          <span className={MONO}>{port.address}</span>
        </Property>
        <Property icon={Lock} label="Reachable from">
          {port.public ? <StatusChip status={{ tone: 'warn', icon: 'alert', label: 'Whole network' }} /> : <StatusChip status={{ tone: 'neutral', icon: 'stop', label: 'This server only' }} />}
        </Property>
      </PanelSection>
      <PanelSection title="Owner">
        <Property icon={Terminal} label="Process">
          {port.process || 'Unknown'}
          {port.pid ? <span className="text-[var(--ink-2)]"> · {port.pid}</span> : null}
        </Property>
        <Property icon={Terminal} label="Container">
          {port.container || 'None, the server itself'}
        </Property>
        {port.app ? (
          <Property icon={Terminal} label="App">
            <AppLink href={`/apps/${encodeURIComponent(port.app)}`} className="rounded-sm font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
              Open {port.app}
            </AppLink>
          </Property>
        ) : null}
      </PanelSection>
      {port.public ? <PanelNote>This port answers any device on your network. If you did not expect that, change the app’s port settings or its published port.</PanelNote> : null}
    </div>
  );
}
