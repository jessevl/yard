/**
 * @file RoutesTab.tsx
 * @description Routes: the clay rings of reach with their legend at the head, the proxy's state, and the routes as rows with Yard's own name first and never on the internet. Every route answers at home and on the tailnet, so a row has only the lock and the globe. A route opens in the side panel (?open=<id>), where it is edited or deleted; the row's menu does the same.
 * Used by: NetworkPage.
 */
import { useEffect, useState } from 'react';
import type { Route } from '@/api';
import { Globe, Home, Lock } from '@/icons/chrome';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { useAppsStore } from '@/stores/appsStore';
import { PanelContent } from '@frameer/shell/StageParts';
import { useHostNetworkStore } from '@/stores/hostNetworkStore';
import { useLocalNamesOff, useNetworkStore } from '@/stores/networkStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { Banner, OUTLINE_BUTTON } from '@/ui/controls';
import { PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';
import type { Status } from '@/ui/status';
import { DeleteRouteDialog } from './DeleteRouteDialog';
import { RouteEditor } from './RouteEditor';
import { RouteRows } from './RouteRows';
import { RoutesSummary } from './RoutesSummary';
import { isRisky } from './portGroups';

const ON: Status = { tone: 'ok', icon: 'check', label: 'On' };
const OFF: Status = { tone: 'neutral', icon: 'dot', label: 'Off' };
const NEVER: Status = { tone: 'neutral', icon: 'stop', label: 'Never' };

export function RoutesTab() {
  const { routes, yardHost, status, warning } = useNetworkStore();
  const localOff = useLocalNamesOff();
  const ports = useHostNetworkStore((s) => s.ports);
  const tailscale = useTailscaleStore((s) => s.status);
  // The rings colour each route by its app and a row names the port its app opens to the network; both are read once if no other page has.
  useEffect(() => {
    if (!useAppsStore.getState().list) void useAppsStore.getState().loadList();
    if (!useHostNetworkStore.getState().ports) void useHostNetworkStore.getState().load();
  }, []);
  // ?open= names the route in the panel: its id, `new` for an empty editor or `yard` for Yard's own name.
  const { id: open, select, clear } = useSelectedRow();
  const [deleting, setDeleting] = useState<Route | null>(null);

  const editing = open && open !== 'new' && open !== 'yard' ? routes.find((route) => route.id === open) : undefined;

  const connected = tailscale?.state === 'Running';
  const proxyProblem = status && (!status.proxyRunning || status.error) ? status.error || 'The proxy is not running, so no route is served right now.' : '';

  // An app's own port open to the whole network (no HTTPS, no Yard sign-in), by app slug.
  const openPorts: Record<string, number> = {};
  for (const port of ports ?? []) if (isRisky(port) && port.app && !openPorts[port.app]) openPorts[port.app] = port.port;

  return (
    <div className="flex flex-col gap-4">
      <RoutesSummary routes={routes} hasYard={yardHost !== ''} />
      {proxyProblem ? (
        <Banner tone="warn" label="Proxy" icon={<Globe className="h-4 w-4" aria-hidden="true" />} title="The proxy is not serving routes" action={<ApplyButton />}>
          {proxyProblem}
        </Banner>
      ) : null}
      {!localOff && status?.namesSetup.state === 'settingUp' ? (
        <Banner tone="info" label=".local names" icon={<Home className="h-4 w-4" aria-hidden="true" />} title="Setting up .local names">
          Yard is adding the small helper that makes .local names work. They start working when it is done.
        </Banner>
      ) : null}
      {!localOff && status?.namesSetup.state === 'failed' ? (
        <Banner tone="warn" label=".local names" icon={<Home className="h-4 w-4" aria-hidden="true" />} title=".local names could not be set up">
          {status.namesSetup.error || 'Adding the .local helper failed.'} Yard tries again in a few minutes.
        </Banner>
      ) : null}
      {warning ? (
        <Banner tone="warn" label="Saved with a warning" icon={<Globe className="h-4 w-4" aria-hidden="true" />} title="Saved, but the proxy was not updated yet" action={<ApplyButton />}>
          {warning} Yard tries again every 30 seconds.
        </Banner>
      ) : null}

      <RouteRows routes={routes} yardHost={yardHost} openId={open} onOpen={select} onDelete={setDeleting} openPorts={openPorts} />
      {routes.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">{yardHost ? 'No app has a route yet.' : 'No routes yet.'} Apps get one when they are deployed with a web port, or add one with New route.</p> : null}

      {open === 'new' ? (
        <PanelContent title="New route">
          <RouteEditor key="new" route={null} onClose={clear} />
        </PanelContent>
      ) : null}
      {editing ? (
        <PanelContent title={editing.host}>
          <RouteEditor key={editing.id} route={editing} onClose={clear} />
        </PanelContent>
      ) : null}
      {open === 'yard' && yardHost ? (
        <PanelContent title={yardHost}>
          <YardRoutePanel host={yardHost} tailnet={connected} />
        </PanelContent>
      ) : null}
      {deleting ? <DeleteRouteDialog route={deleting} onClose={() => setDeleting(null)} onDeleted={() => (open === deleting.id ? clear() : undefined)} /> : null}
    </div>
  );
}

function ApplyButton() {
  const apply = useNetworkStore((s) => s.apply);
  return (
    <button type="button" onClick={() => void apply()} className={OUTLINE_BUTTON}>
      Try again now
    </button>
  );
}

/** Yard's own name: shown, never edited, never public. */
function YardRoutePanel({ host, tailnet }: { host: string; tailnet: boolean }) {
  return (
    <div className="flex flex-col gap-4 p-[18px]" data-testid="yard-route-panel">
      <PanelSection title="Yard itself">
        <Property icon={Home} label="At home">
          <StatusChip status={ON} />
        </Property>
        <Property icon={Lock} label="Tailnet">
          <StatusChip status={tailnet ? ON : OFF} />
        </Property>
        <Property icon={Globe} label="Public">
          <StatusChip status={NEVER} />
        </Property>
      </PanelSection>
      <p className="text-[12.5px] text-[var(--ink-2)]">{host} opens Yard. It is never public: Yard’s own screens are only for your home network and your tailnet, and its name cannot be changed or deleted here.</p>
    </div>
  );
}
