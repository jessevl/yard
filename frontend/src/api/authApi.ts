/**
 * @file authApi.ts
 * @description Typed calls for first-run setup and sign-in (shapes from backend/internal/auth/service.go): whether setup is needed, the two setup steps, sign-in with password and TOTP, who is signed in, sign-out and the list of sessions. Setup and sign-in save the returned token, which signs the app in.
 * Used by: the auth store, through `@/api`.
 *
 * Sign-out and the sessions list belong to the sessions API; until the server has them, a 404 on sign-out counts
 * as success (the token is cleared either way).
 */
import { ClientResponseError, type RecordModel } from 'pocketbase';
import { pb } from './client';

interface SetupStatus {
  /** True while no admin exists: the app shows setup instead of sign-in. */
  needed: boolean;
  /** True on the public sign-in name: the page shows the plain sign-in, and afterwards only what that name allows. */
  gate?: boolean;
}

export interface SetupStart {
  /** Proves the setup code was right; sent back with the finish request. Valid for 15 minutes. */
  setupToken: string;
  /** The TOTP secret in base32, for typing into an authenticator by hand. */
  totpSecret: string;
  /** The same secret as an otpauth:// URL, for the QR code. */
  otpauthUrl: string;
}

export interface SetupFinish {
  setupToken: string;
  /** Becomes the Linux user name: lowercase letters, digits, - and _, starting with a letter. */
  name: string;
  /** Where Yard reaches the owner; also a way to sign in. */
  email: string;
  password: string;
  totpCode: string;
}

export interface Credentials {
  name: string;
  password: string;
  /** The 6-digit code from the authenticator; empty until the server asks for it (admins always have one, a member only with two-step on). */
  code?: string;
}

/** What `GET /api/yard/me` answers. */
export interface Me {
  id: string;
  /** The name they sign in with. */
  linuxName: string;
  name: string;
  email: string;
  /** admin or member. */
  role: 'admin' | 'member';
  /** The first admin, who can't be demoted or removed. */
  owner: boolean;
}

/** One signed-in session (`GET /api/yard/sessions`). */
export interface Session {
  id: string;
  /** True for the session this browser holds. */
  current: boolean;
  ip: string;
  userAgent: string;
  created: string;
  lastSeen: string;
  expires: string;
  /** True for a session started on the public sign-in name ("from the internet"). */
  gate?: boolean;
}

interface AuthResponse {
  token: string;
  record: RecordModel;
}

export async function getSetupStatus(): Promise<SetupStatus> {
  return pb.send<SetupStatus>('/api/yard/setup', { method: 'GET' });
}

export async function startSetup(code: string): Promise<SetupStart> {
  return pb.send<SetupStart>('/api/yard/setup/start', { method: 'POST', body: { code } });
}

/** Creates the first admin and signs them in. */
export async function finishSetup(input: SetupFinish): Promise<void> {
  const auth = await pb.send<AuthResponse>('/api/yard/setup/finish', { method: 'POST', body: input });
  pb.authStore.save(auth.token, auth.record);
}

/** True when the server answered a sign-in with "this account has two-step on: send the code" (the password was right). */
export function needsCode(error: unknown): boolean {
  if (!(error instanceof ClientResponseError) || error.status !== 401) return false;
  const data = (error.response as { data?: { needCode?: boolean } } | undefined)?.data;
  return data?.needCode === true;
}

/** Signs in and keeps the session. */
export async function login(credentials: Credentials): Promise<void> {
  const auth = await pb.send<AuthResponse>('/api/yard/auth/login', { method: 'POST', body: credentials });
  pb.authStore.save(auth.token, auth.record);
}

export async function getMe(): Promise<Me> {
  return pb.send<Me>('/api/yard/me', { method: 'GET' });
}

/** Ends the session on the server, then forgets the token whatever the answer, so sign-out always works. */
export async function logout(): Promise<void> {
  try {
    await pb.send('/api/yard/auth/logout', { method: 'POST' });
  } catch (error) {
    // 404: the server has no sign-out yet; 401: the session had already ended. Both count as signed out.
    if (!(error instanceof ClientResponseError) || (error.status !== 404 && error.status !== 401)) throw error;
  } finally {
    pb.authStore.clear();
  }
}

export async function listSessions(): Promise<Session[]> {
  const res = await pb.send<{ items: Session[] }>('/api/yard/sessions', { method: 'GET' });
  return res.items;
}
