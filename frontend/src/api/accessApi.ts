/**
 * @file accessApi.ts
 * @description The access matrix: which suite app each person has and with which role, and the sign-in with Yard that suite apps send people to. Changes save at once; the server pushes them to the app.
 * Used by: the access store and the Authorize page, through `@/api`.
 */
import { pb } from './client';

/** A person's role in an app: the owner's is fixed, "" is no access. */
export type AppRole = 'owner' | 'admin' | 'member' | '';
/** What a change can set. */
export type AppChoice = 'admin' | 'member' | 'none';

export interface AccessApp {
  id: string;
  name: string;
  state: string;
  /** The app's own words for admin and member (empty until it answered once). */
  roles: Record<string, string>;
  /** The app predates the contract: "Update <app> to manage its people from Yard". */
  unsupported: boolean;
  /** An app outside the suite behind Yard sign-in: only "Can open" or "No access"; admins always can. */
  other?: boolean;
}

export interface AccessCell {
  role: AppRole;
  /** ok, pending ("not sent yet") or unsupported. */
  state: 'ok' | 'pending' | 'unsupported';
  message?: string;
}

export interface AccessPerson {
  id: string;
  owner: boolean;
  apps: Record<string, AccessCell>;
}

export interface Access {
  apps: AccessApp[];
  people: AccessPerson[];
}

export function getAccess(): Promise<Access> {
  return pb.send<Access>('/api/yard/access', { method: 'GET' });
}

/** Sets one or several roles of a person; answers the person's row. */
export function putAccess(person: string, apps: Record<string, AppChoice>): Promise<AccessPerson> {
  return pb.send<AccessPerson>(`/api/yard/access/${encodeURIComponent(person)}`, { method: 'PUT', body: { apps } });
}

/** The query of an app's sign-in link. */
export interface AuthorizeQuery {
  client_id: string;
  redirect_uri: string;
  response_type: string;
  response_mode: string;
  scope: string;
  state: string;
  nonce: string;
}

export function authorizeApp(query: AuthorizeQuery): Promise<{ redirect: string }> {
  return pb.send<{ redirect: string }>('/api/yard/oidc/authorize', { method: 'POST', body: query });
}

