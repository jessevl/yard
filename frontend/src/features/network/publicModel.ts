/**
 * @file publicModel.ts
 * @description What From the internet shows, worked out from the public routes' four stations: each station of one route or of all of them is done, being worked on by Yard, waiting for the person or not started, with a short line under it; the page is "off" (nothing public), "opening" (a route whose router step is not done) or "open"; and the one card the person needs next (Yard is on it, or Your turn). A "no" from inside the home is not proof (hairpin), so reachability alone never makes a station the person's turn before the router step is.
 * Used by: InternetPage, OpeningCard.
 */
import type { PublicStatus, Route } from '@/api';
import { Globe, Lock, Check, Server, type YardIcon } from '@/icons/chrome';
import { formatWhen } from '@/lib/format';
import type { Station, StationState } from '@/ui/homedomain/stations';

export type PublicMode = 'off' | 'opening' | 'open';
type Id = 'name' | 'cert' | 'router' | 'reachable';

export const ICON: Record<Id, YardIcon> = { name: Globe, cert: Lock, router: Server, reachable: Check };
const LABEL: Record<Id, string> = { name: 'Name', cert: 'Certificate', router: 'Router', reachable: 'Reachable' };
const ORDER: Id[] = ['name', 'cert', 'router', 'reachable'];

/** The state of each of one route's four stations. */
export function statesOf(s: PublicStatus): Record<Id, StationState> {
  const name: StationState = s.name.state === 'ok' ? 'done' : s.name.state === 'pending' ? 'busy' : 'you';
  const cert: StationState = s.certificate.state === 'issued' ? 'done' : s.certificate.state === 'pending' ? 'busy' : 'you';
  const router: StationState = s.router.state === 'ok' ? 'done' : name === 'done' && cert === 'done' ? 'you' : 'idle';
  const reachable: StationState = s.reachable.state === 'yes' ? 'done' : s.reachable.state === 'no' && router === 'done' ? 'you' : 'idle';
  return { name, cert, router, reachable };
}

/** Routes that face the internet now, with their stations; one that has no report yet counts as just started. */
export function publicRoutes(routes: readonly Route[]): Route[] {
  return routes.filter((r) => r.public);
}

export function isOpen(route: Route): boolean {
  return route.publicStatus?.router.state === 'ok';
}

export function modeOf(routes: readonly Route[]): PublicMode {
  const pub = publicRoutes(routes);
  if (pub.length === 0) return 'off';
  return pub.every(isOpen) ? 'open' : 'opening';
}

const RANK: Record<StationState, number> = { you: 3, busy: 2, idle: 1, done: 0 };
const worst = (states: StationState[]): StationState => states.reduce<StationState>((a, b) => (RANK[b] > RANK[a] ? b : a), 'done');

const SUB: Record<Id, Record<StationState, string>> = {
  name: { done: 'Points at your home', busy: 'Writing the name…', you: 'Needs your hand', idle: 'Not started' },
  cert: { done: 'Renews by itself', busy: 'Asking… about a minute', you: 'Not issued', idle: 'After the name' },
  router: { done: '', busy: '', you: '', idle: 'After the certificate' },
  reachable: { done: '', busy: '', you: 'Not from this box', idle: 'After the router' },
};

/** The four stations for the routes given (one while it opens, all while open). `ports` words the router line. */
export function stationsFor(routes: readonly Route[], ports: readonly number[], now: Date = new Date()): Station[] {
  const reports = routes.map((r) => r.publicStatus).filter((s): s is PublicStatus => Boolean(s));
  const all = reports.map(statesOf);
  const many = routes.length > 1;
  return ORDER.map((id) => {
    const state: StationState = all.length === 0 ? (id === 'name' ? 'busy' : 'idle') : worst(all.map((s) => s[id]));
    let sub = SUB[id][state];
    if (id === 'name' && state === 'done' && many) sub = `${routes.length} names, at your home`;
    if (id === 'cert' && state === 'done' && !many) {
      const until = /^Valid until (.+?)\.?$/.exec(reports[0]?.certificate.detail ?? '')?.[1];
      if (until) sub = `Until ${until}`;
    }
    if (id === 'router') sub = state === 'done' ? `Port ${ports.join(' and ')} forwarded` : state === 'you' ? `Forward port ${ports.join(' and ')}` : sub;
    if (id === 'reachable' && state === 'done') {
      const at = reports.map((r) => r.checkedAt).filter(Boolean).sort().at(-1);
      sub = at ? `Checked ${formatWhen(at, now)}` : 'Answers over HTTPS';
    }
    return { id, icon: ICON[id], label: LABEL[id], state, sub };
  });
}

/** What the person or Yard does next for one route: the first station that is not done, or null when the route is open. */
export interface Next {
  id: Id;
  who: 'yard' | 'you';
  title: string;
  body: string;
}

export function nextFor(route: Route, ports: readonly number[]): Next | null {
  const s = route.publicStatus;
  if (!s) return { id: 'name', who: 'yard', title: 'Yard is writing the name', body: 'It points the name at your home.' };
  const st = statesOf(s);
  if (st.name !== 'done') {
    return st.name === 'busy'
      ? { id: 'name', who: 'yard', title: 'Yard is writing the name', body: s.name.detail }
      : { id: 'name', who: 'you', title: 'Your turn: point the name at your home', body: s.name.detail };
  }
  if (st.cert !== 'done') {
    return st.cert === 'busy'
      ? { id: 'cert', who: 'yard', title: 'Yard is getting the certificate', body: s.certificate.detail }
      : { id: 'cert', who: 'you', title: 'The certificate was refused', body: s.certificate.detail };
  }
  if (st.router !== 'done') {
    const both = ports.length > 1;
    return { id: 'router', who: 'you', title: 'Your turn: forward one port on your router', body: both ? 'Send TCP ports 80 and 443 to this box. Port 80 is for names outside your home domain’s DNS.' : 'Send TCP port 443 to this box. Port 80 isn’t needed.' };
  }
  return null;
}
