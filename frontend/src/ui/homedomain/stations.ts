/**
 * @file stations.ts
 * @description The five stations of a saved home domain (Address, Certificate, Router, Tailscale, Apps) as the Addresses screen shows them: each is done, being worked on by Yard, waiting for the person, or not started, with a short line under it. The same model gives the headline chip, the cards ("Yard is on it" or "Your turn", one action each) and the "still waiting" flag the polling follows. Built on the checklist in homeDomainModel, so the server's report stays the one source.
 * Used by: AddressPlate, Stations.
 */
import type { HomeDomainStatus } from '@/api';
import { dayText } from '@/pictures/network/model';
import { appsCheck, checklistOf, type Check } from './homeDomainModel';

export type StationId = 'address' | 'cert' | 'router' | 'tailscale' | 'apps';
/** `idle` is not started yet, or optional and left off. */
export type StationState = 'done' | 'busy' | 'you' | 'idle';

export interface Station {
  id: string;
  /** Drawn in the tile while the station is not done, busy or waiting; the Addresses stations have their own. */
  icon?: import('@/icons/chrome').YardIcon;
  label: string;
  state: StationState;
  sub: string;
}

/** What one card asks of the person (or says Yard is doing). */
export interface Todo {
  id: StationId;
  who: 'yard' | 'you';
  title: string;
  body: string;
}

const LABEL: Record<StationId, string> = { address: 'Address', cert: 'Certificate', router: 'Router', tailscale: 'Tailscale', apps: 'Apps' };

function pick(checks: Check[], id: Check['id']): Check {
  const found = checks.find((c) => c.id === id);
  if (!found) throw new Error(`No ${id} check`);
  return found;
}

/** The stations in order. A step that waits on an earlier one is `idle`, so only one thing is ever "being worked on" at the head. */
export function stationsOf(st: HomeDomainStatus): Station[] {
  const checks = checklistOf(st);
  const pub = pick(checks, 'public');
  const router = pick(checks, 'router');
  const cert = pick(checks, 'cert');
  const ts = pick(checks, 'tailscale');
  const apps = appsCheck(st);

  const address: Station = {
    id: 'address',
    label: LABEL.address,
    state: pub.tone === 'ok' ? 'done' : pub.tone === 'warn' || pub.tone === 'bad' ? 'you' : 'busy',
    sub: pub.tone === 'ok' ? `*.${st.domain} → ${st.record.value || 'this box'}` : pub.tone === 'info' ? 'Writing the record…' : pub.word,
  };
  const addressDone = address.state === 'done';

  const certificate: Station = {
    id: 'cert',
    label: LABEL.cert,
    state: cert.tone === 'ok' ? 'done' : cert.tone === 'bad' ? 'you' : addressDone || cert.tone === 'info' && st.cert.state !== 'none' ? 'busy' : 'idle',
    sub: cert.tone === 'ok' ? (st.cert.validUntil ? `Until ${dayText(st.cert.validUntil)}` : 'Issued') : cert.tone === 'bad' ? 'Failed' : addressDone ? 'Asking… about a minute' : 'After the address',
  };

  const routerStation: Station = {
    id: 'router',
    label: LABEL.router,
    state: router.tone === 'ok' ? 'done' : router.tone === 'warn' ? 'you' : 'idle',
    sub: router.tone === 'ok' ? 'Devices at home find it' : router.tone === 'warn' ? router.word : 'After the address',
  };

  const tailscale: Station = {
    id: 'tailscale',
    label: LABEL.tailscale,
    state: ts.tone === 'ok' ? 'done' : ts.tone === 'warn' ? 'you' : ts.tone === 'bad' ? 'you' : ts.word === 'Offering' ? 'busy' : 'idle',
    sub: ts.tone === 'ok' ? 'Approved' : ts.tone === 'warn' ? 'Approve the route' : ts.tone === 'bad' ? 'Failed' : ts.word === 'Offering' ? 'Offering the route…' : 'Optional, for away',
  };

  const before = [address, certificate, routerStation];
  const ready = before.every((s) => s.state === 'done');
  const names = st.appsPending.map((a) => a.name);
  const appsStation: Station = {
    id: 'apps',
    label: LABEL.apps,
    state: apps.tone === 'ok' ? 'done' : ready ? 'you' : 'idle',
    sub: apps.tone === 'ok' ? `${st.apps.length} ${st.apps.length === 1 ? 'app' : 'apps'}` : ready ? `${names.join(', ')} waiting` : 'After the certificate',
  };
  return [address, certificate, routerStation, tailscale, appsStation];
}

/** The cards under the row: one per station that is being worked on or waits for the person (an idle Tailscale is not a card). */
export function todosOf(st: HomeDomainStatus, stations: Station[] = stationsOf(st)): Todo[] {
  const out: Todo[] = [];
  const checks = checklistOf(st);
  for (const s of stations) {
    if (s.state !== 'you' && s.state !== 'busy') continue;
    const check = checks.find((c) => c.id === (s.id === 'address' ? 'public' : s.id));
    if (s.id === 'address')
      out.push(s.state === 'you' ? { id: s.id, who: 'you', title: 'Your turn: add the record by hand', body: check?.detail ?? '' } : { id: s.id, who: 'yard', title: 'Yard is on it: the name', body: 'Writing the record at your DNS provider and checking it.' });
    if (s.id === 'cert')
      out.push(s.state === 'you' ? { id: s.id, who: 'you', title: 'The certificate failed', body: check?.detail ?? '' } : { id: s.id, who: 'yard', title: 'Yard is on it: certificate', body: 'Asking Let’s Encrypt. You can leave this page.' });
    if (s.id === 'router')
      out.push({ id: s.id, who: 'you', title: 'Your turn: let your router hand out the name', body: check?.detail ?? '' });
    if (s.id === 'tailscale')
      out.push(s.state === 'you' && st.tailscale.advertised ? { id: s.id, who: 'you', title: 'Your turn: approve in Tailscale', body: `Approve this box’s route ${st.tailscale.route} once. Yard notices by itself.` } : s.state === 'you' ? { id: s.id, who: 'you', title: 'Tailscale did not take the route', body: check?.detail ?? '' } : { id: s.id, who: 'yard', title: 'Yard is on it: Tailscale', body: 'Offering this box’s address to your tailnet.' });
    if (s.id === 'apps')
      out.push({ id: s.id, who: 'you', title: 'Last step: move your apps to the new names', body: 'Each app restarts once (about a minute). Everyone signs in once more, and installed web apps are added again.' });
  }
  return out;
}

export interface Headline {
  tone: 'ok' | 'warn' | 'info';
  icon: 'check' | 'alert' | 'spin';
  word: string;
}

/** The chip beside the name: how many things wait for the person, how far Yard got, or that it works. */
export function headlineOf(st: HomeDomainStatus, stations: Station[] = stationsOf(st)): Headline {
  const you = stations.filter((s) => s.state === 'you').length;
  const done = stations.filter((s) => s.state === 'done').length;
  if (you > 0) return { tone: 'warn', icon: 'alert', word: you === 1 ? '1 thing to do' : `${you} things to do` };
  if (stations.some((s) => s.state === 'busy' || (s.state === 'idle' && s.id !== 'tailscale'))) return { tone: 'info', icon: 'spin', word: `Getting ready · ${done} of 5 done` };
  const away = stations.find((s) => s.id === 'tailscale')?.state === 'done';
  return { tone: 'ok', icon: 'check', word: away ? 'Working at home and away' : 'Working at home' };
}
