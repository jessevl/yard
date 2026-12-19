/**
 * @file routeText.ts
 * @description Small words for the route rows: the app's letters and hue (the server does not send a route an icon, so they come from its app name), and where a route goes in words.
 * Used by: RouteRows and routesSummary.
 */
import type { Route } from '@/api';
import { hueOf } from '@/lib/hue';

/** Two letters of the app's name, or of the host when the route has no app. */
export function routeInitials(route: Pick<Route, 'app' | 'host'>): string {
  const word = (route.app || route.host).replace(/[^a-zA-Z0-9]/g, '');
  const two = word.slice(0, 2) || '?';
  return two.charAt(0).toUpperCase() + two.slice(1).toLowerCase();
}

export function routeHue(route: Pick<Route, 'app' | 'host'>): string {
  return hueOf(route.app || route.host);
}

/** "Drift · port 8080" for `drift:8080`; the target as it is when it has no port. */
export function goesTo(route: Pick<Route, 'app' | 'target'>): string {
  const port = /:(\d{1,5})$/.exec(route.target)?.[1];
  const app = route.app ? route.app.charAt(0).toUpperCase() + route.app.slice(1) : '';
  if (port) return `${app || route.target.replace(/:\d+$/, '')} · port ${port}`;
  return app ? `${app} · ${route.target}` : route.target;
}

/** The app's name for a sentence: "Jellyfin" for the jellyfin app, the host's first label when the route has no app. */
export function routeLabel(route: Pick<Route, 'app' | 'host'>): string {
  const word = route.app || route.host.split('.')[0] || route.host;
  return word.charAt(0).toUpperCase() + word.slice(1);
}
