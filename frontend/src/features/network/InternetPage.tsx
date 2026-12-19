/**
 * @file InternetPage.tsx
 * @description From the internet, in three states from the public routes' stations: nothing open (the clay gate, what opening takes in three lines, "Open an app…" that picks a route and opens the sheet), opening (the stations Name, Certificate, Router, Reachable and the one card the person needs next) and open (the gate picture whose light is green while every certificate is valid, the stations, the public apps each with a Close button, "Open another…" and "Close all" with a confirm). Under them: the "Sign in from the internet" row with the certificate authority in its menu, the certificate dates, and the public address with Change. While a route is opening the page reads its stations every few seconds.
 * Used by: NetworkPage.
 */
import { useEffect, useState } from 'react';
import type { Route } from '@/api';
import { Lock, Server } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { WayPicture } from '@/pictures/network';
import { useNetworkStore } from '@/stores/networkStore';
import { CORAL_BUTTON, DANGER_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { StationRow } from '@/ui/homedomain/Stations';
import { CertificateDates } from './CertificateDates';
import { GateRow } from './GateRow';
import { useGateWords } from './useGateWords';
import { OpenSheet } from './OpenSheet';
import { OpeningCard } from './OpeningCard';
import { PickRoute } from './PickRoute';
import { PublicApps } from './PublicApps';
import { PublicIpRow } from './PublicIpRow';
import { closePublic } from './routeActions';
import { isOpen, modeOf, publicRoutes, stationsFor } from './publicModel';

const CARD = 'flex flex-col gap-4 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] p-4';
const FACT = 'flex items-start gap-2.5 text-[13.5px] text-[var(--ink)]';

function Off({ onOpen }: { onOpen: () => void }) {
  const { model } = useGateWords();
  return (
    <section aria-label="Nothing is open" className={`${CARD} sm:flex-row sm:items-center`}>
      <div className="flex min-w-0 flex-1 flex-col gap-3">
        <div>
          <h2 className="text-[20px] font-[650] tracking-[-0.01em] text-[var(--ink)]">Nothing is open to the internet</h2>
          <p className="mt-1 text-[14px] text-[var(--ink-2)]">Opening an app makes it reachable by anyone, straight to this box.</p>
        </div>
        <ul className="flex flex-col gap-2.5">
          <li className={FACT}>
            <LineIcon name="tag" size={16} className="mt-0.5 flex-shrink-0" />
            <span>
              You pick a name, like <span className="font-mono">photos.example.net</span>. Yard publishes it and gets the certificate.
            </span>
          </li>
          <li className={FACT}>
            <Lock className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
            <span>You choose who gets in: Yard sign-in, or the app’s own login.</span>
          </li>
          <li className={FACT}>
            <Server className="mt-0.5 h-4 w-4 flex-shrink-0" aria-hidden="true" />
            <span>You forward one port on your router: 443.</span>
          </li>
        </ul>
        <div>
          <button type="button" className={CORAL_BUTTON} onClick={onOpen}>
            Open an app…
          </button>
        </div>
      </div>
      <WayPicture way="public" model={model} className="!h-[130px] !w-[168px] max-sm:!h-[96px] max-sm:!w-[124px]" />
    </section>
  );
}

function Head({ routes, opening, onOpen }: { routes: Route[]; opening: Route[]; onOpen: () => void }) {
  const { model, words } = useGateWords();
  const [all, setAll] = useState(false);
  const steps = useNetworkStore((s) => s.steps);
  const focus = opening.length > 0 ? opening.slice(0, 1) : routes;
  const stations = stationsFor(focus, steps?.ports ?? [443]);
  const first = opening[0];
  const next = first?.publicStatus && stations.some((s) => s.state === 'you');
  return (
    <section aria-label={first ? `Opening ${first.host}` : 'Open to the internet'} className={CARD} data-testid="internet-head">
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2">
        <WayPicture way="public" model={model} />
        <div className="min-w-0 flex-1 basis-[12rem]">
          <h2 className="break-all text-[18px] font-[650] tracking-[-0.01em] text-[var(--ink)]">{first ? `Opening ${first.host}` : `${routes.length} ${routes.length === 1 ? 'app is' : 'apps are'} open to the internet`}</h2>
          <p className="text-[13px] text-[var(--ink-2)]">
            {first ? (next ? 'Not reachable yet. One step is yours.' : 'Not reachable yet. Yard is on it.') : 'Yard keeps their names and certificates current. '}
            {first ? null : <span data-testid="gate-words">{words}</span>}
          </p>
        </div>
        <button type="button" className={OUTLINE_BUTTON} onClick={onOpen}>
          Open another…
        </button>
        <button type="button" className={DANGER_BUTTON} onClick={() => setAll(true)}>
          Close all
        </button>
      </div>
      <StationRow stations={stations} label="Opening progress" />
      {first ? <OpeningCard route={first} steps={steps} /> : null}
      <PublicApps routes={routes} />
      <CertificateDates routes={routes} />
      {all ? (
        <ConfirmDialog
          title="Close everything?"
          actionLabel="Close all"
          onConfirm={async () => {
            for (const route of routes) {
              const problem = await closePublic(route);
              if (problem) return problem;
            }
            return null;
          }}
          onClose={() => setAll(false)}
        >
          <p className="text-[13.5px] text-[var(--ink)]">
            {routes.length === 1 ? `${routes[0]?.host} stops` : `${routes.length} names stop`} answering from the internet and Yard removes {routes.length === 1 ? 'its name' : 'their names'}. At home and on your tailnet every app keeps working.
          </p>
        </ConfirmDialog>
      ) : null}
    </section>
  );
}

export function InternetPage() {
  const routes = useNetworkStore((s) => s.routes);
  const loaded = useNetworkStore((s) => s.loaded);
  const [picking, setPicking] = useState(false);
  const [sheet, setSheet] = useState<Route | null>(null);
  const pub = publicRoutes(routes);
  const mode = modeOf(routes);

  useEffect(() => {
    const store = useNetworkStore.getState();
    void store.loadCertificates();
    void store.loadPublicIp();
    void store.loadSteps(true);
  }, [pub.length]);

  // While a route opens the stations move on their own (Yard writes the name, the proxy gets the certificate): read them again.
  useEffect(() => {
    if (mode !== 'opening') return;
    const timer = setInterval(() => {
      void useNetworkStore.getState().load();
      void useNetworkStore.getState().loadCertificates();
    }, 6000);
    return () => clearInterval(timer);
  }, [mode]);

  if (!loaded) return <p className="text-[13px] text-[var(--ink-2)]">Reading routes…</p>;
  const choose = () => setPicking(true);
  return (
    <div className="flex max-w-[860px] flex-col gap-3">
      {mode === 'off' ? <Off onOpen={choose} /> : <Head routes={pub} opening={pub.filter((r) => !isOpen(r))} onOpen={choose} />}
      <GateRow />
      {mode === 'off' ? null : <PublicIpRow />}
      {picking ? (
        <PickRoute
          routes={routes}
          onClose={() => setPicking(false)}
          onPick={(route) => {
            setPicking(false);
            setSheet(route);
          }}
        />
      ) : null}
      {sheet ? <OpenSheet route={sheet} onClose={() => setSheet(null)} /> : null}
    </div>
  );
}
