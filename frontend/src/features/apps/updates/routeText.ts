/**
 * @file routeText.ts
 * @description Where an app answers: the names of its routes (photos.local) when it has any, otherwise its web port on the name this page was opened with, but only when that port is published beyond loopback. Pure, so the choice between a name and a port is tested.
 * Used by: OpenAt and the app side panel.
 */
import type { App, AppRoute } from '@/api';
import type { NamesState } from '@/stores/updatesStore';

/** A route's address. Names are served over HTTPS by Yard's proxy. */
export function routeUrl(route: Pick<AppRoute, 'host' | 'domainHost'>): string {
  return `https://${route.domainHost || route.host}`;
}

export interface Reach {
  home: AppRoute[];
  tailnet: AppRoute[];
  public: AppRoute[];
  /** The port fallback, only when the app has no route at all and the port is reachable from other machines. */
  port: number | null;
}

/** Whether the app's web port is published on an address other machines can reach (not only on 127.0.0.1 or ::1). */
function reachablePort(app: Pick<App, 'webPort' | 'containers'>): boolean {
  if (!app.webPort) return false;
  const published = app.containers.flatMap((c) => c.ports).filter((p) => p.public === app.webPort && p.proto === 'tcp');
  return published.some((p) => !p.loopback);
}

/** The routes by way in, with the port as the fallback only when there is no route. */
export function reachOf(app: Pick<App, 'webPort' | 'containers'>, routes: readonly AppRoute[] | undefined): Reach {
  const list = routes ?? [];
  return {
    home: list.filter((r) => r.home),
    tailnet: list.filter((r) => r.tailnet),
    public: list.filter((r) => r.public),
    port: list.length === 0 && reachablePort(app) ? (app.webPort ?? null) : null,
  };
}

/** The one address the Open button and the list show: the first home name, else any name, else null. */
export function primaryRoute(routes: readonly AppRoute[] | undefined): AppRoute | null {
  const list = routes ?? [];
  return list.find((r) => r.home) ?? list[0] ?? null;
}

/** A route that really answers: no problem reported, the proxy runs and, for a `.local` name, the names are published. */
export function routeWorks(route: AppRoute, names: NamesState | null | undefined): boolean {
  if (route.problem) return false;
  if (!names) return true;
  if (!names.proxyRunning) return false;
  return route.host.endsWith('.local') && !route.domainHost ? names.namesReady : true;
}

/** The web port on the name this page was opened with. */
export function portUrl(port: number, hostname: string = window.location.hostname): string {
  return `http://${hostname}:${port}`;
}

export interface OpenTarget {
  url: string;
  /** What the list shows: the route's name, or ":9926" for a port. */
  label: string;
  port: number | null;
}

/** Where Open goes for an app: the first working route (home names first), else the published web port on the host Yard is opened on, else null. */
export function openTarget(
  app: Pick<App, 'webPort' | 'containers'>,
  routes: readonly AppRoute[] | undefined,
  names?: NamesState | null,
  hostname?: string,
): OpenTarget | null {
  const list = routes ?? [];
  const working = list.filter((r) => routeWorks(r, names));
  const route = working.find((r) => r.home) ?? working[0];
  if (route) return { url: routeUrl(route), label: route.domainHost || route.host, port: null };
  const port = app.webPort && reachablePort(app) ? app.webPort : null;
  return port ? { url: portUrl(port, hostname), label: `:${port}`, port } : null;
}

/** The one address every Open uses (list, header, side panel, done screen). */
export function openAddress(app: Pick<App, 'webPort' | 'containers'>, routes: readonly AppRoute[] | undefined, names?: NamesState | null, hostname?: string): string | null {
  return openTarget(app, routes, names, hostname)?.url ?? null;
}
