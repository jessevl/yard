/**
 * @file AwayDevices.tsx
 * @description The tailnet's devices for the Away from home page: one row each (a glyph for the system, the name, online or last seen, the tailnet address), a Linux device that is not this box carrying the one-time `tailscale set --accept-routes` hint. A row opens in the side panel with its names, addresses and when it was last seen; devices are added and removed in the Tailscale admin, not here.
 * Used by: AwayPage.
 */
import type { TailscaleDevice } from '@/api';
import { Clock, Globe, Monitor, Server, Terminal } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { formatDateTime } from '@/lib/format';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { PanelContent } from '@frameer/shell/StageParts';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';

const deviceKey = (device: TailscaleDevice) => device.dnsName || device.name;
const MONO = 'font-mono text-xs';

function DevicePanel({ device }: { device: TailscaleDevice }) {
  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="device-panel">
      <PanelSection title="Device">
        <Property icon={Terminal} label="Name">
          {device.name}
        </Property>
        <Property icon={Globe} label="Tailnet name">
          <span className={MONO}>{device.dnsName || 'none'}</span>
        </Property>
        <Property icon={Terminal} label="System">
          {device.os || 'Not reported'}
        </Property>
        <Property icon={Clock} label="Status">
          <StatusChip status={device.online ? { tone: 'ok', icon: 'dot', label: 'Online' } : { tone: 'neutral', icon: 'stop', label: 'Offline' }} />
        </Property>
        {!device.online && device.lastSeen ? (
          <Property icon={Clock} label="Last seen">
            {formatDateTime(device.lastSeen)}
          </Property>
        ) : null}
      </PanelSection>
      <PanelSection title="Addresses">
        {device.ips.length > 0 ? (
          device.ips.map((ip) => (
            <Property key={ip} icon={Globe} label={ip.includes(':') ? 'IPv6' : 'IPv4'}>
              <span className={MONO}>{ip}</span>
            </Property>
          ))
        ) : (
          <PanelNote>No address.</PanelNote>
        )}
      </PanelSection>
      <PanelNote>{device.self ? 'This is this box. ' : ''}Devices are added and removed in the Tailscale admin console, not here.</PanelNote>
    </div>
  );
}

export function Devices({ devices }: { devices: readonly TailscaleDevice[] }) {
  const { id: open, select } = useSelectedRow();
  const current = open ? devices.find((device) => deviceKey(device) === open) : undefined;
  return (
    <>
      <ul className="flex flex-col" aria-label="Tailnet devices">
        {devices.map((device) => {
          const phone = /ios|android/i.test(device.os);
          return (
            <li key={deviceKey(device)} className="border-t border-[var(--line)] first:border-t-0">
              <button
                type="button"
                aria-pressed={open === deviceKey(device)}
                onClick={() => select(deviceKey(device))}
                className="grid w-full items-center gap-x-3 gap-y-0.5 rounded-xl px-1 py-2.5 text-left hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] [grid-template-columns:36px_minmax(0,1fr)_auto]"
              >
                <span aria-hidden="true" className="row-span-2 grid h-9 w-9 place-items-center rounded-[11px] bg-[var(--paper-2)] text-[var(--ink-2)]">
                  {device.self ? <Server className="h-[18px] w-[18px]" /> : phone ? <LineIcon name="smartphone" size={18} /> : <Monitor className="h-[18px] w-[18px]" />}
                </span>
                <b className="truncate text-[13.5px] font-[600] text-[var(--ink)]">
                  {device.name}
                  {device.self ? <span className="font-normal text-[var(--ink-2)]"> · this box</span> : null}
                </b>
                <span className="font-mono text-xs text-[var(--ink-2)]">{device.online ? device.ips[0] ?? '' : device.lastSeen ? `Last seen ${formatDateTime(device.lastSeen)}` : ''}</span>
                <span className="col-span-2 flex flex-wrap items-center gap-x-3 text-xs text-[var(--ink-2)]">
                  <StatusChip status={device.online ? { tone: 'ok', icon: 'dot', label: 'Online' } : { tone: 'neutral', icon: 'stop', label: 'Offline' }} />
                  <span>{device.os || 'System not reported'}</span>
                  {/linux/i.test(device.os) && !device.self ? <span>Run <code className="font-mono">tailscale set --accept-routes</code> once</span> : null}
                </span>
              </button>
            </li>
          );
        })}
      </ul>
      {current ? (
        <PanelContent title={current.name}>
          <DevicePanel device={current} />
        </PanelContent>
      ) : null}
    </>
  );
}
