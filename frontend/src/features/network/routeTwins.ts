/**
 * @file routeTwins.ts
 * @description A route has one name, and a .local name can never be public, so opening a .local route to the internet saves a second route for the same app and target on the public name. The list hides that twin and shows its name on the .local route's row, with the globe on, so the person sees one app with one globe.
 * Used by: RouteRows, routesSummary, PickRoute.
 */
import type { Route } from '@/api';
import { isLocalName } from './routeForm';

const same = (a: Route, b: Route) => a.target === b.target && a.app === b.app;

/** The public route that belongs to a .local route: same app and target on a name of its own. */
export function twinOf(route: Route, routes: readonly Route[]): Route | undefined {
  if (route.public || !isLocalName(route.host)) return undefined;
  return routes.find((r) => r.public && !isLocalName(r.host) && r.id !== route.id && same(r, route));
}

/** A public route that only exists as the twin of a .local one. */
export function isTwin(route: Route, routes: readonly Route[]): boolean {
  return route.public && !isLocalName(route.host) && routes.some((r) => !r.public && isLocalName(r.host) && same(r, route));
}

/** The routes as the list shows them: twins folded into their .local route. */
export function listed(routes: readonly Route[]): Route[] {
  return routes.filter((r) => !isTwin(r, routes));
}
