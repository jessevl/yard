/**
 * @file remoteApi.ts
 * @description Tailscale: status and devices, install (a job), sign-in link, sign-out and the certificate (contract: docs/api/network.md, Tailscale).
 * Used by: the Tailscale store and the Remote access tab, through `@/api`.
 */
import { pb } from './client';

export interface TailscaleDevice {
  name: string;
  dnsName: string;
  os: string;
  ips: string[];
  online: boolean;
  lastSeen: string;
  self: boolean;
}

export interface TailscaleStatus {
  installed: boolean;
  /** tailscaled's own state (`NeedsLogin`, `Running`, `Stopped`, `Starting`) or `NotInstalled` / `NotRunning`. */
  state: string;
  authURL: string;
  tailnet: string;
  name: string;
  https: boolean;
  certReady: boolean;
  devices: TailscaleDevice[];
}

const BASE = '/api/yard/tailscale';

export async function getTailscale(): Promise<TailscaleStatus> {
  return pb.send<TailscaleStatus>(BASE, { method: 'GET' });
}

/** Starts the install job and returns its id. */
export async function installTailscale(): Promise<string> {
  const answer = await pb.send<{ job: string }>(`${BASE}/install`, { method: 'POST' });
  return answer.job;
}

export async function loginTailscale(): Promise<{ authURL: string; state: string }> {
  return pb.send<{ authURL: string; state: string }>(`${BASE}/login`, { method: 'POST' });
}

export async function logoutTailscale(): Promise<void> {
  await pb.send(`${BASE}/logout`, { method: 'POST' });
}

export async function getTailscaleCert(): Promise<void> {
  await pb.send(`${BASE}/cert`, { method: 'POST' });
}
