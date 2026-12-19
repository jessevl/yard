/**
 * @file networkApi.ts
 * @description Routes, the proxy, the certificate authority settings, the router steps for public routes, the local CA and forward-auth grants (contract: docs/api/network.md).
 * Used by: the network store and the Network screens, through `@/api`.
 */
import { pb } from './client';

export type ChecklistState = 'yes' | 'no' | 'off' | 'unavailable';

export interface ChecklistItem {
  id: string;
  label: string;
  state: ChecklistState;
  detail: string;
  required: boolean;
}

/** What the person confirmed for going public. */
interface RouteChecklist {
  appLogin: boolean;
  adminBlocked: boolean;
}

export interface Route {
  id: string;
  host: string;
  app: string;
  target: string;
  home: boolean;
  tailnet: boolean;
  public: boolean;
  forwardAuth: boolean;
  rateLimit: boolean;
  checklist: RouteChecklist;
  /** The .local name also answers plain HTTP to home-network clients. */
  homeHttp: boolean;
  /** On a suite app's route: share links, sync and Cast pass Yard's sign-in; the app checks its own key. */
  keyedDoors: boolean;
  problem: string;
  publicChecklist: { ready: boolean; items: ChecklistItem[] };
  /** Only on a route that faces the internet now: the four stations. */
  publicStatus?: PublicStatus;
}

/** One station of a public route: the state word of the server and a sentence. */
interface PublicStation<S extends string = string> {
  state: S;
  detail: string;
  /** Only on the certificate: `dns-01` (a managed name) or `http-01` (the fallback, needs port 80 too). */
  method?: 'dns-01' | 'http-01';
}

/** Name, certificate, router and reachability of a public route (docs/api/network.md). */
export interface PublicStatus {
  name: PublicStation<'ok' | 'pending' | 'error' | 'manual'>;
  certificate: PublicStation<'issued' | 'pending' | 'error'>;
  router: PublicStation<'ok' | 'unknown'>;
  reachable: PublicStation<'yes' | 'no' | 'unknown'>;
  checkedAt: string;
}

/** The answer of a check from the box; a "no" from inside is no proof (hairpin). */
export interface PublicCheckResult {
  host: string;
  dns: 'ok' | 'wrong' | 'missing';
  cert: 'ok' | 'pending' | 'error';
  reachable: 'yes' | 'no' | 'unknown';
  detail: string;
  checkedAt: string;
}

/** The home's public address, where it came from and the settings that decide it. */
export interface PublicIp {
  address: string;
  source: 'tailscale' | 'lookup' | 'manual' | '';
  lookupUrl: string;
  defaultLookupUrl: string;
  manual: string;
  checkedAt: string;
  error: string;
}

/** What the server accepts to create or replace a route. */
export interface RouteInput {
  host: string;
  app: string;
  target: string;
  home: boolean;
  tailnet: boolean;
  public: boolean;
  forwardAuth: boolean;
  rateLimit: boolean;
  checklist: RouteChecklist;
  homeHttp: boolean;
  keyedDoors: boolean;
}

/** "Sign in from the internet". */
export interface GateSettings {
  enabled: boolean;
  /** The public sign-in name, kept while the gate is off. */
  host: string;
  /** The address the apps are given; empty while off. */
  url: string;
  /** Everything that name answers, "METHOD path": all else is a 404. */
  paths: string[];
  /** Hosts of the public routes that need the gate: every public suite app and every public app with Yard sign-in. */
  publicRoutes: string[];
}

interface RouteList {
  yardHost: string;
  routes: Route[];
  gate?: GateSettings;
}

/** A saved route, with word when the proxy could not be updated right away. */
interface RouteSaved {
  route: Route;
  warning?: string;
}

interface AcmeSettings {
  directory: string;
  default: boolean;
  email: string;
}

export interface NetworkStatus {
  proxyRunning: boolean;
  error: string;
  applied: string;
  yardHost: string;
  names: string[];
  /** False once .local names are turned off: Yard announces none and the apps are opened at their home domain names. Absent on older servers (on). */
  localNames?: boolean;
  /** False once the admin stopped counting this network's IPv6 addresses as home. Absent on older servers (on). */
  ipv6Home?: boolean;
  /** Install of avahi-daemon for .local names; state is empty before the first name is published. */
  namesSetup: { state: '' | 'settingUp' | 'ready' | 'failed'; error: string; job: string };
  acme: AcmeSettings;
  problems: Record<string, string>;
  /** Set while a home domain is saved: its names have real certificates, so plain HTTP and trusting Yard's authority are not offered. Absent on older servers. */
  homeDomain?: string;
  hideHomeHttp?: boolean;
  hideCATrust?: boolean;
}

export interface PublicSteps {
  lanAddresses: string[];
  ports: number[];
  /** True while every public name gets its certificate over DNS-01, so only 443 is forwarded. */
  dns01?: boolean;
  steps: string[];
}

interface CaCertificate {
  subject: string;
  notBefore: string;
  notAfter: string;
  sha256: string;
  file: string;
}

interface TrustPlatform {
  id: string;
  name: string;
  steps: string[];
}

export interface CaInfo {
  certificate: CaCertificate;
  platforms: TrustPlatform[];
}

const BASE = '/api/yard';

export async function listRoutes(): Promise<RouteList> {
  return pb.send<RouteList>(`${BASE}/routes`, { method: 'GET' });
}

export async function createRoute(input: RouteInput): Promise<RouteSaved> {
  return pb.send<RouteSaved>(`${BASE}/routes`, { method: 'POST', body: input });
}

export async function updateRoute(id: string, input: RouteInput): Promise<RouteSaved> {
  return pb.send<RouteSaved>(`${BASE}/routes/${encodeURIComponent(id)}`, { method: 'PATCH', body: input });
}

/** Deletes a route; the answer carries a warning when the proxy could not be updated (the server sends 204 otherwise). */
export async function deleteRoute(id: string): Promise<{ warning?: string }> {
  const answer = await pb.send<{ warning?: string } | null>(`${BASE}/routes/${encodeURIComponent(id)}`, { method: 'DELETE' });
  return answer ?? {};
}

export async function getNetworkStatus(): Promise<NetworkStatus> {
  return pb.send<NetworkStatus>(`${BASE}/network/status`, { method: 'GET' });
}

export async function applyNetwork(): Promise<void> {
  await pb.send(`${BASE}/network/apply`, { method: 'POST' });
}

/** An empty directory restores the default authority. */
export async function saveAcme(input: { directory: string; email: string }): Promise<AcmeSettings> {
  const answer = await pb.send<{ acme: AcmeSettings }>(`${BASE}/network/acme`, { method: 'PATCH', body: input });
  return answer.acme;
}

/** Turns the gate on or off and saves its name; the answer may carry a warning when the proxy was not updated yet. */
export async function saveGate(input: { enabled: boolean; host: string }): Promise<{ gate: GateSettings; warning?: string }> {
  return pb.send<{ gate: GateSettings; warning?: string }>(`${BASE}/network/gate`, { method: 'PUT', body: input });
}

/** Turns the announcing of .local names on or off; off needs a home domain. The answer is the network status. */
export async function saveLocalNames(on: boolean): Promise<{ status: NetworkStatus; warning?: string }> {
  return pb.send<{ status: NetworkStatus; warning?: string }>(`${BASE}/network/local-names`, { method: 'PUT', body: { on } });
}

/** Counts this network's IPv6 addresses as home, or not. The answer is the network status. */
export async function saveIPv6Home(on: boolean): Promise<{ status: NetworkStatus }> {
  return pb.send<{ status: NetworkStatus }>(`${BASE}/network/ipv6-home`, { method: 'PUT', body: { on } });
}

export async function getPublicSteps(): Promise<PublicSteps> {
  return pb.send<PublicSteps>(`${BASE}/network/public`, { method: 'GET' });
}

/** Opens https://<host>/ from the box and reports the name, the certificate and whether anything answered. `host` must be a public name of this box. */
export async function checkPublic(host: string): Promise<PublicCheckResult> {
  return pb.send<PublicCheckResult>(`${BASE}/network/public/check`, { method: 'POST', body: { host } });
}

/** `refresh` learns the address now; a plain read never makes a request. */
export async function getPublicIp(refresh = false): Promise<PublicIp> {
  const answer = await pb.send<{ publicIp: PublicIp }>(`${BASE}/network/public-ip${refresh ? '?refresh=1' : ''}`, { method: 'GET' });
  return answer.publicIp;
}

/** Either part may be left out; an empty `lookupUrl` is the default, an empty `manual` is "learn it". */
export async function savePublicIp(input: { lookupUrl?: string; manual?: string }): Promise<PublicIp> {
  const answer = await pb.send<{ publicIp: PublicIp }>(`${BASE}/network/public-ip`, { method: 'PUT', body: input });
  return answer.publicIp;
}

export async function getCaInfo(): Promise<CaInfo> {
  return pb.send<CaInfo>(`${BASE}/network/ca`, { method: 'GET' });
}

/** Where the root certificate (never the key) can be fetched. Open to private and tailnet addresses without a session, so a signed-out visitor can use it as a plain link. */
export function caCertificateUrl(): string {
  return pb.buildURL(`${BASE}/network/ca/root.crt`);
}

/** The root certificate as a blob, for the trust card in Network. */
export async function downloadCaCertificate(): Promise<Blob> {
  const response = await fetch(pb.buildURL(`${BASE}/network/ca/root.crt`), { headers: { Authorization: pb.authStore.token } });
  if (!response.ok) throw new Error(`Yard answered ${response.status}`);
  return response.blob();
}

/** Asks for the URL that hands the visitor to the app's own name with a one-time code. */
export async function grantForwardAuth(rd: string): Promise<string> {
  const answer = await pb.send<{ url: string }>(`${BASE}/auth/forward/grant`, { method: 'POST', body: { rd } });
  return answer.url;
}

/** The certificate the proxy holds for one public route; the three strings are empty while it has none. Dates are RFC 3339 in UTC. */
export interface RouteCertificate {
  domain: string;
  issuer: string;
  notBefore: string;
  notAfter: string;
}

/** The certificate of each public route, sorted by domain (read only). */
export async function getCertificates(): Promise<RouteCertificate[]> {
  const answer = await pb.send<{ certificates: RouteCertificate[] }>(`${BASE}/network/certificates`, { method: 'GET' });
  return answer.certificates;
}
