/**
 * @file graphicsApi.ts
 * @description The server's NVIDIA graphics card (contract: docs/api/graphics.md): where it is on the way to being usable by apps, what a setup would install, and starting that setup. Yard never restarts by itself after one.
 * Used by: graphicsStore (Host › Compass and Host › Hardware), through `@/api`.
 */
import { pb } from './client';

type GraphicsState = 'none' | 'tooOld' | 'unsupported' | 'driverOld' | 'driverMissing' | 'toolkitMissing' | 'notRunning' | 'restart' | 'ready';

export interface GraphicsStatus {
  state: GraphicsState;
  /** The state in a sentence or two; empty without a card. */
  message: string;
  card: { slot: string; deviceId: string; name: string } | null;
  driver: { running: string; installed: string };
  toolkit: boolean;
  /** A setup has something to do. */
  canSetUp: boolean;
  /** The setup that is queued or running, or the last one when it failed. */
  job: { id: string; status: 'queued' | 'running' | 'failed' | 'cancelled'; error?: string } | null;
}

export interface GraphicsPlan {
  /** The driver branch ("595"); empty when it stays as it is or is not known yet. */
  driver: string;
  needsDriver: boolean;
  packages: string[];
  /** Roughly, in bytes; 0 when not known yet. */
  download: number;
  /** NVIDIA's package source is added. */
  addsSource: boolean;
  /** Why the setup would not work, in plain words; empty when nothing is in the way. */
  problem: string;
}

export async function getGraphics(): Promise<GraphicsStatus> {
  return pb.send<GraphicsStatus>('/api/yard/host/graphics', { method: 'GET' });
}

export async function getGraphicsPlan(): Promise<GraphicsPlan> {
  return pb.send<GraphicsPlan>('/api/yard/host/graphics/plan', { method: 'GET' });
}

export async function setUpGraphics(): Promise<{ job: { id: string } }> {
  return pb.send<{ job: { id: string } }>('/api/yard/host/graphics/setup', { method: 'POST' });
}
