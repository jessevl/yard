/**
 * @file routesSummary.ts
 * @description The three lines beside the rings: how many routes answer at home and away (Yard's own name counts), which are on the internet (their names), and how many are behind Yard sign-in with the one notable exception in words. A route is behind Yard sign-in when it is Yard itself, a suite app's or has the lock on; an app of another kind on the internet (itself or through its public twin) is guarded there by its own login and is named as such when nothing else is open.
 * Used by: RoutesSummary.
 */
import type { Route } from '@/api';
import { alwaysLocked } from './routeForm';
import { listed, twinOf } from './routeTwins';
import { routeLabel } from './routeText';

export interface RoutesSummaryLines {
  home: { count: number; note: string };
  internet: { count: number; note: string };
  signIn: { locked: number; total: number; note: string };
}


export function summarise(all: readonly Route[], hasYard: boolean): RoutesSummaryLines {
  const routes = listed(all);
  const yard = hasYard ? 1 : 0;
  const total = routes.length + yard;
  const publicRoutes = all.filter((r) => r.public);
  const unlocked = routes.filter((r) => !r.forwardAuth && !alwaysLocked(r));
  const open = unlocked.filter((r) => !r.public);
  const ownLogin = routes.filter((r) => (r.public || twinOf(r, all)) && !alwaysLocked(r) && !(twinOf(r, all) ?? r).forwardAuth);
  let note = 'Everything signs in with Yard';
  if (open.length === 1 && open[0]) note = `${routeLabel(open[0])} is open to your network`;
  else if (open.length > 1) note = `${open.length} routes are open to your network`;
  else if (ownLogin.length === 1 && ownLogin[0]) note = `${routeLabel(ownLogin[0])} uses its own login`;
  else if (ownLogin.length > 1) note = `${ownLogin.length} public apps use their own login`;
  return {
    home: { count: total, note: 'your network and your tailnet' },
    internet: { count: publicRoutes.length, note: publicRoutes.length ? publicRoutes.map((r) => r.host).join(' · ') : 'nothing is open' },
    signIn: { locked: total - unlocked.length, total, note },
  };
}


