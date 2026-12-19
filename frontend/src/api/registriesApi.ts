/**
 * @file registriesApi.ts
 * @description Private registry sign-ins: list, add or replace, test and remove (contract: docs/api/registries.md). The password or token is write-only; reads return it masked.
 * Used by: the registries store and the Registries card on the Docker images page, through `@/api`.
 */
import { pb } from './client';

export interface RegistryLogin {
  host: string;
  username: string;
  /** Always the mask; the real value is never sent back. */
  secret: string;
}

export interface RegistryTest {
  ok: boolean;
  message?: string;
}

const BASE = '/api/yard/registries';

export async function listRegistries(): Promise<RegistryLogin[]> {
  const answer = await pb.send<{ registries: RegistryLogin[] }>(BASE, { method: 'GET' });
  return answer.registries;
}

/** Saves a sign-in. `warning` is set when it was saved but the docker sign-in file could not be written. */
export async function saveRegistry(input: { host: string; username: string; secret: string }): Promise<{ registry: RegistryLogin; warning?: string }> {
  return pb.send<{ registry: RegistryLogin; warning?: string }>(BASE, { method: 'POST', body: input });
}

export async function testRegistry(host: string): Promise<RegistryTest> {
  return pb.send<RegistryTest>(`${BASE}/${encodeURIComponent(host)}/test`, { method: 'POST' });
}

export async function removeRegistry(host: string): Promise<void> {
  await pb.send(`${BASE}/${encodeURIComponent(host)}`, { method: 'DELETE' });
}
