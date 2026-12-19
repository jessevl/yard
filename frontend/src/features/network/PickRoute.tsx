/**
 * @file PickRoute.tsx
 * @description "Open an app…": a short list of the routes that are not on the internet yet, to pick the one to open. Choosing one opens the "Open to the internet" sheet. Yard's own name is not listed, and a suite app is listed whether or not Sign in from the internet is on (the sheet offers to turn it on).
 * Used by: InternetPage.
 */
import type { Route } from '@/api';
import { Dialog } from '@/ui/Dialog';
import { OUTLINE_BUTTON } from '@/ui/controls';
import { useAppsStore } from '@/stores/appsStore';
import { AppIcon } from '@/ui/controls';
import { useDomainOf } from './domainName';
import { twinOf } from './routeTwins';
import { routeHue, routeInitials, routeLabel } from './routeText';

export function PickRoute({ routes, onPick, onClose }: { routes: readonly Route[]; onPick: (route: Route) => void; onClose: () => void }) {
  const apps = useAppsStore((s) => s.list?.apps);
  const domainOf = useDomainOf();
  // A route with a public twin (routeTwins) is already open.
  const free = routes.filter((r) => !r.public && !twinOf(r, routes));
  return (
    <Dialog title="Open which app?" onClose={onClose} footer={<button type="button" className={OUTLINE_BUTTON} onClick={onClose}>Cancel</button>}>
      {free.length === 0 ? (
        <p className="py-2 text-[13.5px] text-[var(--ink-2)]">Every route is open already. Add one under Routes first.</p>
      ) : (
        <ul aria-label="Routes to open" className="flex flex-col gap-1.5 pb-2 pt-1">
          {free.map((route) => (
            <li key={route.id}>
              <button type="button" onClick={() => onPick(route)} className="flex w-full items-center gap-3 rounded-2xl bg-[var(--paper-2)] p-2.5 text-left hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                <AppIcon initials={routeInitials(route)} hue={routeHue(route)} size="md" app={apps?.find((a) => a.slug === route.app)} />
                <span className="min-w-0">
                  <span className="block text-[13.5px] font-[600] text-[var(--ink)]">{routeLabel(route)}</span>
                  <span className="block break-all font-mono text-[12px] text-[var(--ink-2)]">{domainOf(route.host) ?? route.host}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  );
}
