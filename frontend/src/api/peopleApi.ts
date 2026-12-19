/**
 * @file peopleApi.ts
 * @description People: the list with outside-change flags and the Linux users Yard has not adopted, adding and adopting, edits (name, note, sudo, SSH keys), passwords, authenticators, accepting what a scan flagged, removal, and the own-password call (contract: docs/api/people.md). Also the session list actions and the audit log, which belong to the People section (contract: docs/api/auth.md).
 * Used by: the people store and the People screens, through `@/api`.
 */
import { pb } from './client';

export type Role = 'admin' | 'member';
/** The Linux login of an admin: none, a shell, or a shell with sudo. */
export type LoginChoice = 'none' | 'shell' | 'sudo';
/** What a person may do with one share. */
export type ShareChoice = 'none' | 'read' | 'write';
export type SambaState = 'ok' | 'pending' | 'missing' | 'changed' | 'none' | 'off';

interface Flag {
  code: string;
  message: string;
}

interface ShareAccess {
  id: string;
  name: string;
  level: string;
}

export interface Person {
  id: string;
  /** The name they sign in with (and their Linux login's name when they have one). */
  linuxName: string;
  name: string;
  email: string;
  role: Role;
  /** The first admin: fixed. */
  owner: boolean;
  login: LoginChoice;
  /** The Linux password waits for their next sign-in. */
  loginPending: boolean;
  /** The hidden Samba account that opens their shares, "" while they have none. */
  shareUser: string;
  uid: number;
  sudo: boolean;
  ssh: boolean;
  sshKeys: string[];
  totp: boolean;
  note: string;
  adopted: boolean;
  flags: Flag[];
  samba: SambaState;
  lastSeen: string | null;
  you: boolean;
  shares: ShareAccess[];
  home?: string;
  /** When the home folder last changed (RFC 3339, UTC); null without a home folder or when it cannot be read. */
  homeChangedAt: string | null;
}

/** A human Linux user Yard does not manage yet. */
export interface FoundUser {
  linuxName: string;
  name: string;
  uid: number;
  shell: string;
  home: string;
  canLogIn: boolean;
}

export interface PeopleList {
  people: Person[];
  found: FoundUser[];
  systemHidden: number;
}

export interface NewPerson {
  linuxName: string;
  name: string;
  email: string;
  role: Role;
  password: string;
  note?: string;
  login?: LoginChoice;
  sshKeys?: string[];
  /** Share id to access, from the start. */
  shares?: Record<string, ShareChoice>;
}

/** An admin's authenticator, shown once. */
export interface Authenticator {
  totpSecret: string;
  otpauthUrl: string;
}

export interface PersonCreated extends Partial<Authenticator> {
  person: Person;
  warnings: string[];
}

export interface PersonPatch {
  name?: string;
  note?: string;
  email?: string;
  role?: Role;
  login?: LoginChoice;
  sshEnabled?: boolean;
  sshKeys?: string[];
  /** Replaces the person's access: share id to access. */
  shares?: Record<string, ShareChoice>;
}

/** A change to a person; a new authenticator comes with it when it made them an admin. */
export type PersonUpdated = Person & Partial<Authenticator>;

export interface Removed {
  filesAt: string;
  warnings: string[];
}

const BASE = '/api/yard/people';

export async function listPeople(): Promise<PeopleList> {
  return pb.send<PeopleList>(BASE, { method: 'GET' });
}

export async function scanPeople(): Promise<PeopleList> {
  return pb.send<PeopleList>(`${BASE}/scan`, { method: 'POST' });
}

export async function createPerson(input: NewPerson): Promise<PersonCreated> {
  return pb.send<PersonCreated>(BASE, { method: 'POST', body: input });
}

export async function adoptPerson(input: NewPerson): Promise<PersonCreated> {
  return pb.send<PersonCreated>(`${BASE}/adopt`, { method: 'POST', body: input });
}

export async function updatePerson(id: string, patch: PersonPatch): Promise<PersonUpdated> {
  return pb.send<PersonUpdated>(`${BASE}/${encodeURIComponent(id)}`, { method: 'PATCH', body: patch });
}

export async function setPersonPassword(id: string, password: string): Promise<void> {
  await pb.send(`${BASE}/${encodeURIComponent(id)}/password`, { method: 'POST', body: { password } });
}

export async function resetAuthenticator(id: string): Promise<Authenticator> {
  return pb.send<Authenticator>(`${BASE}/${encodeURIComponent(id)}/totp`, { method: 'POST' });
}

export async function acceptChange(id: string): Promise<Person> {
  return pb.send<Person>(`${BASE}/${encodeURIComponent(id)}/accept`, { method: 'POST' });
}

/** `apps` says per installed suite app whether the person's things there are kept (the default) or deleted. */
export async function removePerson(id: string, confirm: string, moveHomeTo: string, apps: Record<string, 'keep' | 'delete'> = {}): Promise<Removed> {
  return pb.send<Removed>(`${BASE}/${encodeURIComponent(id)}/remove`, { method: 'POST', body: { confirm, moveHomeTo, apps } });
}

/** The page without a session: changes one's own password with the current one. */
export async function changeOwnPassword(input: { name: string; currentPassword: string; newPassword: string; code: string }): Promise<void> {
  // Never sends a stored token: the page may be open on a phone that was never signed in.
  await pb.send('/api/yard/me/password', { method: 'POST', body: input, headers: { Authorization: '' } });
}

export interface AuditEntry {
  id: string;
  created: string;
  actor: string;
  actorName: string | null;
  action: string;
  target: string;
  ip: string;
  detail: unknown;
}

interface AuditPage {
  items: AuditEntry[];
  next: string | null;
}

export interface AuditFilter {
  /** "user:<id>", "system" and so on; exact. */
  actor?: string;
  /** The word before the first dot of the action ("disks" for disks.setup). */
  area?: string;
  /** A piece of the target text. */
  target?: string;
}

export async function listAudit(options: { limit?: number; before?: string } & AuditFilter = {}): Promise<AuditPage> {
  const query: Record<string, string | number> = { limit: options.limit ?? 50 };
  if (options.before) query.before = options.before;
  if (options.actor) query.actor = options.actor;
  if (options.area) query.area = options.area;
  if (options.target) query.target = options.target;
  return pb.send<AuditPage>('/api/yard/audit', { method: 'GET', query });
}

export async function revokeSession(id: string): Promise<void> {
  await pb.send(`/api/yard/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export async function revokeOtherSessions(): Promise<number> {
  const answer = await pb.send<{ revoked: number }>('/api/yard/sessions/revoke-others', { method: 'POST' });
  return answer.revoked;
}
