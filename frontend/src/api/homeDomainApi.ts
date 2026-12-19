/**
 * @file homeDomainApi.ts
 * @description The home domain: status, the provider registry, the domain picker, save, test and remove (contract: docs/api/network.md, "Home domain"). Saving, testing, listing and removing are the owner's.
 * Used by: the home domain store and the Network screens, through `@/api`.
 */
import { pb } from './client';

export interface HomeField {
  name: string;
  label: string;
  secret: boolean;
  optional: boolean;
  multiline: boolean;
  default: string;
  help: string;
}

export interface HomeProvider {
  id: string;
  label: string;
  guided: boolean;
  steps: string[];
  scopes: string;
  zoneIsDomain: boolean;
  fields: HomeField[];
}

export type HomeCredentials = Record<string, string>;

interface HomeCert {
  state: 'none' | 'pending' | 'staging' | 'production' | 'error';
  staging: boolean;
  issuer: string;
  validUntil: string;
  error: string;
}

export interface HomeManualRecord {
  name: string;
  type: string;
  value: string;
}

export interface HomeNameProblem {
  name: string;
  routerAnswer: string;
  publicAnswer: string;
}

interface HomeRecord {
  state: 'pending' | 'ok' | 'manual' | 'error';
  error: string;
  value: string;
  checkedAt: string;
  publicResolves: boolean;
  routerResolves: boolean;
  rebindingHint: string;
  nameProblems: HomeNameProblem[];
  nameHint: string;
  parentWildcard: string;
  cacheNote: string;
  manual: HomeManualRecord | null;
}

interface HomeTailscale {
  running: boolean;
  route: string;
  advertised: boolean;
  approved: boolean;
  adminUrl: string;
  error: string;
}

export interface HomeAppPending {
  app: string;
  name: string;
}

export interface HomeDomainStatus {
  configured: boolean;
  domain: string;
  provider: string;
  providerLabel: string;
  credentialsSet: boolean;
  apps: { app: string; host: string }[];
  cert: HomeCert;
  record: HomeRecord;
  tailscale: HomeTailscale;
  hideHomeHttp: boolean;
  hideCATrust: boolean;
  error: string;
  /** Suite apps whose environment differs from what they would get now (a domain set, changed or removed). */
  appsPending: HomeAppPending[];
}

interface HomeDomainList {
  listed: boolean;
  domains: string[];
  error?: string;
}

export interface HomeInput {
  provider: string;
  domain?: string;
  credentials: HomeCredentials;
}

const URL = '/api/yard/network/home-domain';

export async function getHomeDomain(): Promise<HomeDomainStatus> {
  return (await pb.send<{ homeDomain: HomeDomainStatus }>(URL, { method: 'GET' })).homeDomain;
}

export async function listHomeProviders(): Promise<HomeProvider[]> {
  const answer = await pb.send<{ providers: HomeProvider[] }>(`${URL}/providers`, { method: 'GET' });
  // The server leaves empty strings, lists and flags out of the JSON.
  return answer.providers.map((p) => ({
    ...p,
    guided: Boolean(p.guided),
    steps: p.steps ?? [],
    scopes: p.scopes ?? '',
    zoneIsDomain: Boolean(p.zoneIsDomain),
    fields: p.fields.map((f) => ({ ...f, secret: Boolean(f.secret), optional: Boolean(f.optional), multiline: Boolean(f.multiline), default: f.default ?? '', help: f.help ?? '' })),
  }));
}

export async function listHomeDomains(input: HomeInput): Promise<HomeDomainList> {
  return pb.send<HomeDomainList>(`${URL}/domains`, {
    method: 'POST',
    body: input,
  });
}

export async function saveHomeDomain(input: HomeInput): Promise<{ homeDomain: HomeDomainStatus; warning?: string }> {
  return pb.send<{ homeDomain: HomeDomainStatus; warning?: string }>(URL, {
    method: 'PUT',
    body: input,
  });
}

/** Removes the domain; the answer carries a warning when the record or the proxy could not be cleaned up (the server sends 204 otherwise). */
export async function removeHomeDomain(): Promise<{ warning?: string }> {
  const answer = await pb.send<{ warning?: string } | null>(URL, {
    method: 'DELETE',
  });
  return answer ?? {};
}

/** Recreates the suite apps in `appsPending` with the domain's names, one at a time (owner only). Returns the job's id. */
export async function applyHomeApps(): Promise<string> {
  return (await pb.send<{ job: { id: string } }>(`${URL}/apply-apps`, { method: 'POST' })).job.id;
}

interface HomeTestStep {
  step: 'zone' | 'write' | 'delete';
  ok: boolean;
  detail: string;
}

interface HomeTestResult {
  ok: boolean;
  steps: HomeTestStep[];
}

/** Tries the credentials without saving: finds the zone, writes a test record and deletes it again. Empty input tests the saved setting. */
export async function testHomeDomain(input?: HomeInput): Promise<HomeTestResult> {
  return pb.send<HomeTestResult>(`${URL}/test`, { method: 'POST', body: input ?? {} });
}

interface HomeDetect {
  /** The provider id, or "" when the name servers are not one Yard knows. */
  provider: string;
  nameservers: string[];
}

/** Which provider hosts a domain's DNS, from its name servers. Null when this Yard has no such endpoint (404) or the lookup failed: the picker then shows no suggestion. */
export async function detectHomeProvider(domain: string): Promise<HomeDetect | null> {
  try {
    const answer = await pb.send<Partial<HomeDetect>>(`${URL}/detect?domain=${encodeURIComponent(domain)}`, { method: 'GET' });
    return { provider: answer.provider ?? '', nameservers: answer.nameservers ?? [] };
  } catch {
    return null;
  }
}

/** Checks the whole chain again now and returns the fresh status. Null when this Yard has no such endpoint (404): the "Check again" button is then hidden. */
export async function checkHomeDomain(): Promise<HomeDomainStatus | null> {
  try {
    return (await pb.send<{ homeDomain: HomeDomainStatus }>(`${URL}/check`, { method: 'POST' })).homeDomain;
  } catch (error) {
    if (typeof error === 'object' && error !== null && 'status' in error && error.status === 404) return null;
    throw error;
  }
}
