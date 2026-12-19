/**
 * @file routeForm.ts
 * @description The route editor's form as plain data: from a route to the form and back to what the server takes, and the public checklist worked out from the form as it stands, so the person sees what is missing before pressing Save. The server checks the same rules again (docs/api/network.md).
 * Used by: RouteEditor, OpenSheet and the route rows.
 */
import type { ChecklistItem, ChecklistState, Route, RouteInput } from '@/api';

export interface RouteForm {
  host: string;
  app: string;
  target: string;
  public: boolean;
  forwardAuth: boolean;
  rateLimit: boolean;
  appLogin: boolean;
  adminBlocked: boolean;
  /** Kept as it is: the app panel switches it. */
  homeHttp: boolean;
  /** Share links, sync and Cast pass Yard's sign-in on a suite app's route. */
  keyedDoors: boolean;
}

/** The bundled suite apps: their routes follow the gate's rules. */
export const SUITE_APPS = ['harbour', 'drift', 'lighthouse', 'reel'];

export function isSuiteApp(app: string): boolean {
  return SUITE_APPS.includes(app.trim());
}

export function emptyForm(): RouteForm {
  return { host: '', app: '', target: '', public: false, forwardAuth: true, rateLimit: false, appLogin: false, adminBlocked: false, homeHttp: false, keyedDoors: false };
}

export function toForm(route: Route): RouteForm {
  return {
    host: route.host.endsWith('.local') ? route.host.slice(0, -'.local'.length) : route.host,
    app: route.app,
    target: route.target,
    public: route.public,
    forwardAuth: route.forwardAuth,
    rateLimit: route.rateLimit,
    appLogin: route.checklist.appLogin,
    adminBlocked: route.checklist.adminBlocked,
    homeHttp: route.homeHttp,
    keyedDoors: route.keyedDoors ?? false,
  };
}

/** What the server takes. Confirmations only count while the route is public, so they are not kept for a route that is not. */
export function toInput(form: RouteForm): RouteInput {
  return {
    host: fullHost(form.host),
    app: form.app.trim(),
    target: form.target.trim(),
    // Every route answers at home and on the tailnet: there are no switches, so both are always sent.
    home: true,
    tailnet: true,
    public: form.public,
    // On a public app Yard's sign-in needs the gate; publicCheck says so before this is sent.
    forwardAuth: form.forwardAuth,
    rateLimit: form.rateLimit,
    checklist: { appLogin: form.appLogin, adminBlocked: form.adminBlocked },
    // Plain HTTP needs a .local name and no sign-in in front; an edit that breaks one of them turns it off.
    homeHttp: form.homeHttp && !form.forwardAuth && isLocalName(form.host),
    // Only a suite app's route has keyed doors; the server checks again.
    keyedDoors: form.keyedDoors && isSuiteApp(form.app),
  };
}

/**
 * The route's full name from what the person typed: a bare prefix ("photos") is a home name and gets `.local`
 * (with a home domain set it also answers as photos.<domain>); a name with a dot is taken as is (a public name on
 * their own domain).
 */
export function fullHost(name: string): string {
  const n = name.trim().toLowerCase();
  if (!n || n.includes('.')) return n;
  return `${n}.local`;
}

/** A `.local` name only exists on the home network, so it can never be public. Takes a full name or a bare prefix. */
export function isLocalName(host: string): boolean {
  return fullHost(host).endsWith('.local');
}

export interface PublicCheck {
  items: ChecklistItem[];
  /** Why the route cannot go public yet: the first required item that is not yes, in words. */
  blocker: string;
}

/** The checklist for the form as it stands. The server's own details (for a saved route) replace the generic ones. */
export function publicCheck(form: RouteForm, saved?: Route, gateOn = false): PublicCheck {
  // A public suite app route is always behind Yard's sign-in while the gate is on, and the superuser pages are shut by Yard.
  if (gateOn && isSuiteApp(form.app)) form = { ...form, forwardAuth: true, appLogin: true, adminBlocked: true };
  const detail = (id: string, fallback: string) => saved?.publicChecklist.items.find((item) => item.id === id)?.detail || fallback;
  const rateState: ChecklistState = saved?.publicChecklist.items.find((item) => item.id === 'rateLimit')?.state ?? 'unavailable';
  // Yard sign-in is a valid guard on a public route while the gate is on; with it off the app stands on its own login.
  const yardGuards = form.forwardAuth && gateOn;
  const loginOk = form.appLogin || yardGuards;
  const items: ChecklistItem[] = [
    { id: 'https', label: 'HTTPS only', state: 'yes', detail: detail('https', 'Public names are served over HTTPS with a real certificate.'), required: false },
    {
      id: 'appLogin',
      label: 'The app has its own login',
      state: loginOk ? 'yes' : 'no',
      detail: detail('appLogin', yardGuards ? 'Yard sign-in in front covers this.' : 'Confirm that anyone reaching the app has to sign in to it.'),
      required: true,
    },
    { id: 'adminBlocked', label: 'Admin pages are blocked', state: form.adminBlocked ? 'yes' : 'no', detail: detail('adminBlocked', 'Confirm that the app’s admin pages cannot be reached by strangers.'), required: true },
    { id: 'forwardAuth', label: 'Yard sign-in in front', state: yardGuards ? 'yes' : 'off', detail: detail('forwardAuth', 'Through Sign in from the internet: people you choose in Access.'), required: false },
    { id: 'rateLimit', label: 'Slow down failed sign-ins', state: rateState, detail: detail('rateLimit', 'The proxy Yard ships cannot do this for an app’s own login page.'), required: false },
  ];
  let blocker = '';
  if (isLocalName(form.host)) blocker = 'A .local name only works at home. Use your own domain to make this route public.';
  else if (form.forwardAuth && !gateOn && !form.appLogin) blocker = 'Turn on Sign in from the internet first, or let the app’s own login guard it.';
  else if (!loginOk) blocker = 'Confirm that the app has its own login.';
  else if (!form.adminBlocked) blocker = 'Confirm that the app’s admin pages are blocked.';
  return { items, blocker };
}

/** Whether the form can be saved: a name and a target, and a public route must pass its checklist. */
export function formProblem(form: RouteForm, saved?: Route, gateOn = false): string {
  if (!form.host.trim()) return 'Give the route a name.';
  if (!form.target.trim()) return 'Say where it goes, like immich-server:2283.';
  if (form.public && isSuiteApp(form.app) && !gateOn) return 'Turn on Sign in from the internet (Domains and HTTPS) before a suite app can be public.';
  if (form.public) return publicCheck(form, saved, gateOn).blocker;
  return '';
}

/** Always locked: a suite app signs in with Yard, so its lock cannot be taken off. */
export function alwaysLocked(route: Pick<Route, 'app'>): boolean {
  return isSuiteApp(route.app);
}

/** The domain of a public name: everything after its first label. */
function parentOf(host: string): string {
  const parts = host.split('.');
  return parts.length > 2 ? parts.slice(1).join('.') : '';
}

/**
 * A first guess for the public name of a route, on the domain the person already uses for the internet: another public route's, the sign-in name's, else the home domain's parent (home.example.net gives example.net). Empty when there is nothing to go on.
 */
export function suggestPublicName(route: Pick<Route, 'host'>, others: { publicHosts: readonly string[]; gateHost: string; homeDomain: string }): string {
  if (!isLocalName(route.host)) return route.host;
  const label = route.host.replace(/\.local$/, '');
  const domain = [...others.publicHosts, others.gateHost].map(parentOf).find(Boolean) || parentOf(others.homeDomain);
  return domain ? `${label}.${domain}` : '';
}

/** Why a typed public name cannot be used, in words; empty when it can. */
export function publicNameProblem(name: string, homeDomain: string): string {
  const n = name.trim().toLowerCase();
  if (!n.includes('.') || n.endsWith('.')) return 'Type the full name, like photos.example.net.';
  if (n.endsWith('.local')) return 'A .local name only works at home. Use your own domain.';
  if (homeDomain && (n === homeDomain || n.endsWith(`.${homeDomain}`))) return `Names under ${homeDomain} are only for home and your tailnet. Use another name.`;
  return '';
}
