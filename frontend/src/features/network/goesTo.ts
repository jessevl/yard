/**
 * @file goesTo.ts
 * @description The places a route can go, from the apps Yard already knows: for each app, each port its containers listen on as `<container>:<port>`, with the app's web port marked. Used by the editor's "Goes to" picker so the person chooses an app and a port instead of typing a container name.
 * Used by: GoesToPicker.
 */
import type { App } from '@/api';

export interface GoesToOption {
  /** What the route stores: `<container>:<port>`. */
  target: string;
  port: number;
  /** The port the app's page opens (the one most routes want). */
  web: boolean;
}

/** The choices for one app, the web port first. Only TCP ports of running or stopped containers the app owns. */
export function optionsOf(app: Pick<App, 'webPort' | 'containers'>): GoesToOption[] {
  const seen = new Set<string>();
  const out: GoesToOption[] = [];
  for (const container of app.containers) {
    for (const port of container.ports) {
      if (port.proto && port.proto !== 'tcp') continue;
      const target = `${container.name}:${port.private}`;
      if (seen.has(target)) continue;
      seen.add(target);
      out.push({ target, port: port.private, web: app.webPort !== undefined && port.public === app.webPort });
    }
  }
  return out.sort((a, b) => Number(b.web) - Number(a.web) || a.port - b.port);
}

/** The app and option a stored target matches, if any. */
export function findOption(apps: readonly App[], target: string): { app: App; option: GoesToOption } | null {
  for (const app of apps) {
    const option = optionsOf(app).find((o) => o.target === target.trim());
    if (option) return { app, option };
  }
  return null;
}
