/**
 * @file AppPanelSections.tsx
 * @description The panel sections of App detail that read more than the app: "Reachable at" with a switch each for the Tailnet and Public ways in (they change the app's routes; turning Public on asks first, because it puts the app on the internet) and for plain HTTP at home on its .local names (with a line on what it costs) and "Backups" with the jobs that cover the app and how their last run ended.
 * Used by: AppPanel.
 */
import { useEffect, useState } from 'react';
import type { App, AppRoute } from '@/api';
import { Check, Globe, Home, Lock } from '@/icons/chrome';
import { formatWhen } from '@/lib/format';
import { useAppPanelStore } from '@/stores/appPanelStore';
import { useLocalNamesOff, useNetworkStore } from '@/stores/networkStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { ConfirmDialog } from '@/ui/ConfirmDialog';
import { ErrorLine } from '@/ui/Page';
import { PanelNote, PanelSection, Property } from '@/ui/Property';
import { StatusChip } from '@/ui/StatusChip';
import { AppLink } from '@frameer/shell/AppLink';
import { jobChip, jobsCovering, lastFinished } from './appPanelText';
import { reachOf, routeUrl } from './updates/routeText';

function Later({ children }: { children: string }) {
  return <span className="text-[12.5px] text-[var(--ink-2)]">{children}</span>;
}

/** The names of some routes as links; the problem of a route that is not served is said next to it. */
function Names({ routes, fallback }: { routes: readonly AppRoute[]; fallback: string }) {
  // While .local names are off only the home domain name is shown.
  const localOff = useLocalNamesOff();
  if (routes.length === 0) return fallback ? <Later>{fallback}</Later> : null;
  return (
    <>
      {routes.map((r) => {
        const domain = r.domainHost;
        const link = (
          <a key={r.id} href={domain ? `https://${domain}` : routeUrl(r)} target="_blank" rel="noreferrer" className="truncate rounded-sm text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" title={r.problem || undefined}>
            {domain ?? r.host}
            {r.problem ? <span className="sr-only"> (not served right now: {r.problem})</span> : null}
          </a>
        );
        return domain && !localOff ? (
          <span key={r.id} className="flex min-w-0 flex-col">
            {link}
            <span className="truncate text-[12px] text-[var(--ink-2)]">{r.host}</span>
          </span>
        ) : (
          link
        );
      })}
    </>
  );
}

export function Switch({ label, checked, busy, onChange }: { label: string; checked: boolean; busy: boolean; onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={busy}
      onClick={() => onChange(!checked)}
      className="relative h-5 w-9 flex-shrink-0 rounded-full border border-[var(--line-2)] bg-[var(--paper-3)] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] disabled:opacity-60 aria-checked:border-[var(--coral)] aria-checked:bg-[var(--coral)]"
    >
      <span aria-hidden="true" className={`absolute top-0.5 h-3.5 w-3.5 rounded-full bg-[var(--paper)] shadow-sm transition-all ${checked ? 'left-[18px]' : 'left-0.5'}`} />
    </button>
  );
}

/** A way in with a switch: on when any route of the app has it. Changing it changes every route of the app. */
function WayRow({ app, way, label, aria, routes, only }: { app: App; way: 'tailnet' | 'public' | 'homeHttp'; label: string; aria: string; routes: readonly AppRoute[]; only?: (r: AppRoute) => boolean }) {
  const every = useUpdatesStore((s) => s.routes?.[app.slug]) ?? [];
  // The routes the switch changes: all of them, or only those the way applies to.
  const all = only ? every.filter(only) : every;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState(false);
  const on = routes.length > 0;
  const apply = async (next: boolean) => {
    setBusy(true);
    setError(null);
    for (const route of all.filter((r) => Boolean(r[way]) !== next)) {
      const problem = await useAppPanelStore.getState().setWay(route.id, way, next);
      if (problem) {
        setError(problem);
        break;
      }
    }
    setBusy(false);
  };
  const change = (next: boolean) => {
    if (next && way === 'public') setAsking(true);
    else void apply(next);
  };
  return (
    <>
      <Property icon={way === 'tailnet' ? Lock : way === 'homeHttp' ? Home : Globe} label={label}>
        {way === 'homeHttp' ? <HttpNames routes={routes} /> : <Names routes={routes} fallback="" />}
        {all.length === 0 ? <Later>No route yet</Later> : <Switch label={aria} checked={on} busy={busy} onChange={change} />}
      </Property>
      <ErrorLine message={error} />
      {asking ? (
        <ConfirmDialog
          title={`Put ${app.name} on the internet`}
          actionLabel="Make it public"
          onConfirm={async () => {
            await apply(true);
            return null;
          }}
          onClose={() => setAsking(false)}
        >
          <p>Anyone on the internet can reach {app.name} at its public name once the router steps on the Network page are done. Yard adds no login in front of it unless the route asks for one.</p>
        </ConfirmDialog>
      ) : null}
    </>
  );
}

/** Plain HTTP at home is for .local names without Yard's sign-in in front; the server checks the same. */
function httpCapable(r: AppRoute): boolean {
  return r.home && r.host.endsWith('.local') && !r.forwardAuth;
}

/** The http:// addresses of the routes that answer plain HTTP. */
function HttpNames({ routes }: { routes: readonly AppRoute[] }) {
  return (
    <>
      {routes.map((r) => (
        <a key={r.id} href={`http://${r.host}`} target="_blank" rel="noreferrer" className="truncate rounded-sm text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
          http://{r.host}
        </a>
      ))}
    </>
  );
}

export function ReachSection({ app }: { app: App }) {
  const routes = useUpdatesStore((s) => s.routes?.[app.slug]);
  const reach = reachOf(app, routes);
  // While a home domain is set its names have real certificates and plain HTTP is not offered.
  const hideHttp = useNetworkStore((s) => s.status?.hideHomeHttp === true);
  useEffect(() => {
    if (!useNetworkStore.getState().loaded) void useNetworkStore.getState().load();
  }, []);
  return (
    <PanelSection title="Reachable at">
      <Property icon={Home} label="At home">
        {reach.port ? `${window.location.hostname}:${reach.port}` : <Names routes={reach.home} fallback={app.webPort ? 'Not on the home network' : 'No web port'} />}
      </Property>
      {reach.home.some(httpCapable) && !hideHttp ? (
        <WayRow app={app} way="homeHttp" label="HTTP at home" aria="Also over plain HTTP at home" routes={reach.home.filter((r) => r.homeHttp)} only={httpCapable} />
      ) : null}
      {reach.home.some((r) => r.homeHttp) && !hideHttp ? <PanelNote>Over plain HTTP, anyone on your home network can read what passes, passwords included, and some browser features stay off. HTTPS keeps working beside it.</PanelNote> : null}
      <WayRow app={app} way="tailnet" label="Tailnet" aria="Reachable through Tailscale" routes={reach.tailnet} />
      <WayRow app={app} way="public" label="Public" aria="Public on the internet" routes={reach.public} />
      {reach.port ? <PanelNote>This app has no name yet, so it answers on its port. Names like photos.local with HTTPS come from routes on the Network page.</PanelNote> : null}
    </PanelSection>
  );
}

export function BackupsSection({ app }: { app: App }) {
  const jobs = useAppPanelStore((s) => s.jobs);
  useEffect(() => {
    void useAppPanelStore.getState().loadBackups();
  }, [app.slug]);
  const covering = jobsCovering(jobs, app.slug);
  return (
    <PanelSection title="Backups">
      {jobs === null ? (
        <PanelNote>Reading the backup jobs…</PanelNote>
      ) : covering.length === 0 ? (
        <PanelNote>
          No backup job covers this app.{' '}
          <AppLink href="/backups" className="text-[var(--coral-ink)] hover:underline">
            Set one up on Backups.
          </AppLink>
        </PanelNote>
      ) : (
        covering.map((job) => (
          <Property key={job.id} icon={Check} label={job.name} testId={`backup-${job.id}`}>
            <StatusChip status={jobChip(job, formatWhen(lastFinished(job)))} />
          </Property>
        ))
      )}
    </PanelSection>
  );
}
