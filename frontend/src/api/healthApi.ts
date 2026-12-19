/**
 * @file healthApi.ts
 * @description The server's health answer: that it runs, and its version.
 * Used by: the Overview page, through `@/api`.
 */
import { pb } from './client';

export interface Health {
  status: string;
  version: string;
  /** The engine's and the distribution's versions; only a signed-in request gets them. */
  docker?: string;
  os?: string;
}

export async function getHealth(): Promise<Health> {
  return pb.send<Health>('/api/health', { method: 'GET' });
}
