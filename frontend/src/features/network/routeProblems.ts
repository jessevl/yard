/**
 * @file routeProblems.ts
 * @description What a route's problem sentence means and what fixes it, in plain words: "<container> has no network address", "<container> is not running" and "no container named <name>" each get an explanation and the actions that mend it (open the app, edit the route). The server's sentence stays the headline; this adds the "why" and the "what now". Pure, so the words are tested.
 * Used by: RouteRows.
 */
import type { Route } from '@/api';

export interface ProblemHelp {
  /** Why it happens and what to do, in a sentence or two. */
  text: string;
  /** The buttons: the app's page (where Start and the Compose tab are), and the route's own editor. */
  actions: readonly ('app' | 'edit')[];
}

export function routeProblemHelp(problem: string, route: Pick<Route, 'app'>): ProblemHelp | null {
  const noAddress = /^(.+) has no network address$/.exec(problem);
  if (noAddress) {
    return {
      text: `${noAddress[1]} is not on a Docker network, so Yard has no address to send visitors to. This happens when the app turns networking off (network_mode: none) or was started without a network. ${route.app ? 'Open the app, take that setting out of its Compose tab and save and redeploy it, or' : 'Edit the route and'} send visitors to a port the app publishes on this server instead.`,
      actions: route.app ? ['app', 'edit'] : ['edit'],
    };
  }
  if (/ is not running$/.test(problem)) {
    return { text: `The container is stopped, so there is nothing to send visitors to. Start ${route.app ? 'the app' : 'it'} and the route works again; nothing needs to change here.`, actions: route.app ? ['app'] : ['edit'] };
  }
  if (/^no container named /.test(problem)) {
    return { text: 'No container has that name any more, perhaps because the app was renamed, recreated or removed. Edit the route to pick another container and port, or delete it.', actions: ['edit'] };
  }
  return null;
}
