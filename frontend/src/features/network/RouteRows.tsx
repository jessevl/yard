/**
 * @file RouteRows.tsx
 * @description The routes as rows: the app's letters (a shield for Yard itself), the name (the address on your home domain first, the .local name under it), where it goes, the lock (Yard sign-in in front, saved at once; suite apps and Yard are always locked), the globe (on the internet: opens the "Open to the internet" sheet, or asks before closing) and the menu (edit, delete). Notes sit under a row (RouteNotes). Yard's own row has its globe disabled for good.
 * Used by: RoutesTab.
 */
import { useState } from 'react';
import { requestErrorMessage, type Route } from '@/api';
import { Shield } from '@/icons/chrome';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { useAppsStore } from '@/stores/appsStore';
import { useLocalNamesOff, useNetworkStore } from '@/stores/networkStore';
import { AppIcon } from '@/ui/controls';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { RowMenu } from '@/ui/RowMenu';
import { DomainLink } from './DomainLink';
import { useDomainOf } from './domainName';
import { GlobeButton, LockButton } from './RouteButtons';
import { RouteNotes } from './RouteNotes';
import { GateAsk } from './GateAsk';
import { OpenSheet } from './OpenSheet';
import { closePublic } from './routeActions';
import { alwaysLocked, formProblem, toForm, toInput } from './routeForm';
import { twinOf, listed } from './routeTwins';
import { goesTo, routeHue, routeInitials } from './routeText';

const GRID = 'grid grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_auto_auto_auto] items-center gap-x-2.5 gap-y-2 px-3.5 py-3 max-sm:grid-cols-[minmax(0,1fr)_auto_auto_auto]';

interface Props {
  routes: readonly Route[];
  yardHost: string;
  openId: string | null;
  onOpen: (id: string) => void;
  onDelete: (route: Route) => void;
  /** The port each app publishes to the whole network, by app slug. */
  openPorts?: Readonly<Record<string, number>>;
}

function NameBlock({ localOff, title, local, domain, extra, onOpen, selected }: { localOff: boolean; title: string; local: string; domain: string | null; /** The public name of a route on the internet through a twin. */ extra?: string; onOpen: () => void; selected: boolean }) {
  return (
    <div className="min-w-0">
      <button type="button" onClick={onOpen} aria-current={selected || undefined} className="block max-w-full break-all rounded-sm text-left font-mono text-[13.5px] font-medium text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
        {title}
      </button>
      {domain ? <DomainLink domain={domain} local={localOff ? extra : extra ? `${local} · ${extra}` : local} /> : extra ? <span className="block break-all text-[12px] text-[var(--ink-2)]">{extra}</span> : null}
    </div>
  );
}

export function RouteRows({ routes, yardHost, openId, onOpen, onDelete, openPorts = {} }: Props) {
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState<string | null>(null);
  const [making, setMaking] = useState<Route | null>(null);
  const [closing, setClosing] = useState<Route | null>(null);
  const [askGate, setAskGate] = useState<Route | null>(null);
  const gateOn = useNetworkStore((s) => s.gate?.enabled === true);
  const apps = useAppsStore((st) => st.list?.apps);
  const domainOf = useDomainOf();
  const localOff = useLocalNamesOff();
  const yardDomain = domainOf(yardHost);

  const toggleLock = async (route: Route, gateJustOn = false) => {
    const form = { ...toForm(route), forwardAuth: !route.forwardAuth };
    // Yard's sign-in on a public app that is not the suite's needs the gate: explain, and offer to turn it on.
    if (form.forwardAuth && route.public && !gateOn && !gateJustOn) {
      setAskGate(route);
      return;
    }
    const problem = formProblem(form, route, gateOn || gateJustOn);
    setErrors((current) => ({ ...current, [route.id]: problem }));
    if (problem) return;
    setBusy(route.id);
    try {
      await useNetworkStore.getState().save(route.id, toInput(form));
    } catch (reason) {
      setErrors((current) => ({ ...current, [route.id]: requestErrorMessage(reason, 'Yard could not save the route.') }));
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <ul aria-label="Routes" className="flex flex-col divide-y divide-[var(--line)] rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)]">
        {yardHost ? (
          <li className={GRID} data-testid="route-yard">
            <div className="flex min-w-0 items-center gap-3">
              <GlyphTile size={30}>
                <Shield className="h-4 w-4" aria-hidden="true" />
              </GlyphTile>
              <NameBlock localOff={localOff} title={yardDomain ?? yardHost} local={yardHost} domain={yardDomain} selected={openId === 'yard'} onOpen={() => onOpen('yard')} />
            </div>
            <span className="truncate text-[12.5px] text-[var(--ink-2)] max-sm:hidden">Yard itself</span>
            <LockButton name={yardHost} locked fixed onToggle={() => undefined} />
            <GlobeButton name={yardHost} on={false} never onPress={() => undefined} />
            <RowMenu label={`${yardHost} actions`} items={[{ label: 'Open', onSelect: () => onOpen('yard') }]} />
          </li>
        ) : null}
        {listed(routes).map((route) => {
          const twin = twinOf(route, routes);
          const online = route.public || Boolean(twin);
          const domain = domainOf(route.host);
          const fixed = alwaysLocked(route);
          return (
            <li key={route.id} className={GRID} data-testid={`route-${route.host}`}>
              <div className="flex min-w-0 items-center gap-3">
                <AppIcon initials={routeInitials(route)} hue={routeHue(route)} size="md" app={apps?.find((a) => a.slug === route.app)} />
                <NameBlock localOff={localOff} title={domain ?? route.host} local={route.host} extra={twin?.host} domain={domain} selected={openId === route.id} onOpen={() => onOpen(route.id)} />
              </div>
              <span className="truncate text-[12.5px] text-[var(--ink-2)] max-sm:hidden">{goesTo(route)}</span>
              <LockButton name={route.host} locked={route.forwardAuth} fixed={fixed} busy={busy === route.id} onToggle={() => void toggleLock(route)} />
              <GlobeButton name={route.host} on={online} busy={busy === route.id} onPress={() => (twin || route.public ? setClosing(twin ?? route) : setMaking(route))} />
              <RowMenu
                label={`${route.host} actions`}
                items={[
                  { label: 'Edit', onSelect: () => onOpen(route.id) },
                  { label: 'Delete route…', danger: true, onSelect: () => onDelete(route) },
                ]}
              />
              <RouteNotes route={route} online={online} yardSignIn={twin ? twin.forwardAuth : route.forwardAuth} openPort={openPorts[route.app]} error={errors[route.id]} onEdit={() => onOpen(route.id)} />
            </li>
          );
        })}
      </ul>
      {askGate ? (
        <GateAsk
          host={askGate.host}
          onClose={() => setAskGate(null)}
          onOn={() => {
            const route = askGate;
            setAskGate(null);
            void toggleLock(route, true);
          }}
        />
      ) : null}
      {making ? <OpenSheet route={making} onClose={() => setMaking(null)} /> : null}
      {closing ? (
        <ConfirmDialog title={`Close ${closing.host}?`} actionLabel="Close it" onConfirm={() => closePublic(closing)} onClose={() => setClosing(null)}>
          <p className="text-[13.5px] text-[var(--ink)]">{closing.host} stops answering from the internet. At home and on your tailnet it keeps working, and the app keeps running.</p>
        </ConfirmDialog>
      ) : null}
    </>
  );
}
