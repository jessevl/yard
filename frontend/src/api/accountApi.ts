/**
 * @file accountApi.ts
 * @description Your account: what every signed-in person, a member included, may read and change about themselves: name, e-mail, password with the current one, two-step sign-in, and the shares they open with how to connect. Contract: docs/api/people.md ("Your account").
 * Used by: the Your account page, through `@/api`.
 */
import { pb } from './client';
import type { Authenticator } from './peopleApi';

export interface Account {
  id: string;
  name: string;
  /** The name they sign in with. */
  signInName: string;
  email: string;
  role: 'admin' | 'member';
  owner: boolean;
  /** An authenticator is set up. Admins always have one. */
  twoStep: boolean;
  login: 'none' | 'shell' | 'sudo';
}

interface AccountChange {
  name?: string;
  email?: string;
  currentPassword?: string;
  newPassword?: string;
}

interface MyShare {
  name: string;
  level: 'read' | 'write';
  /** The path to type in Windows' File Explorer. */
  windows: string;
  /** The address for Finder's Connect to Server. */
  mac: string;
}

export interface MyShares {
  shares: MyShare[];
  /** The user name Windows or macOS asks for; the password is their Yard password. */
  username: string;
  samba: 'ok' | 'pending' | 'none' | 'off' | 'missing' | 'changed';
}

const BASE = '/api/yard/account';

export async function getAccount(): Promise<Account> {
  return pb.send<Account>(BASE, { method: 'GET' });
}

/** Saves a change. A new e-mail or password ends every token of the account, so the answer carries a fresh one for this session, which is kept here. */
export async function patchAccount(change: AccountChange): Promise<Account> {
  const answer = await pb.send<Account & { token?: string }>(BASE, { method: 'PATCH', body: change });
  const { token, ...account } = answer;
  if (token && pb.authStore.record) pb.authStore.save(token, pb.authStore.record);
  return account;
}

/** Starts two-step sign-in: a new key to scan. It is on once a code from it is confirmed. */
export async function startTwoStep(): Promise<Authenticator> {
  return pb.send<Authenticator>(`${BASE}/two-step`, { method: 'POST' });
}

export async function confirmTwoStep(code: string): Promise<Account> {
  return pb.send<Account>(`${BASE}/two-step/confirm`, { method: 'POST', body: { code } });
}

export async function stopTwoStep(password: string, code: string): Promise<Account> {
  return pb.send<Account>(`${BASE}/two-step`, { method: 'DELETE', body: { password, code } });
}

export async function getMyShares(): Promise<MyShares> {
  return pb.send<MyShares>(`${BASE}/shares`, { method: 'GET' });
}
