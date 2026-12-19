/**
 * @file deployApi.ts
 * @description Creating, editing, removing and adopting apps and the app actions start, stop, restart and recreate (contract: docs/api/apps.md, "Deploying apps" and "Actions"). Analysis is what the editor shows as "What Yard found".
 * Used by: the compose editor, the app actions and the adopt flow, through `@/api`.
 */
import { ClientResponseError } from 'pocketbase';
import { pb } from './client';

type ServiceRole = 'web' | 'database' | 'worker';

export interface AnalysisService {
  name: string;
  image: string;
  tag: string;
  role: ServiceRole;
  /** The kind of database for a database service ("postgres"). */
  database?: string;
  healthcheck: boolean;
  restart: string;
  line?: number;
}

interface AnalysisPort {
  service: string;
  container: number;
  published?: number;
  proto: string;
  line?: number;
}

interface AnalysisFolder {
  path: string;
  services: string[];
  targets: string[];
  kind: 'folder' | 'file' | 'system';
  exists: boolean;
  create: boolean;
  inApp?: boolean;
  line?: number;
}

export interface AnalysisVariable {
  name: string;
  services: string[];
  status: 'set' | 'default' | 'missing';
  secret: boolean;
  generate: boolean;
  value?: string;
  default?: string;
}

export interface AnalysisIssue {
  code: string;
  message: string;
  service?: string;
  line?: number;
}

/** One bind source the App data suggestion would move. */
export interface Analysis {
  valid: boolean;
  services: AnalysisService[];
  ports: AnalysisPort[];
  webPort?: { service: string; container: number; published?: number; source: 'label' | 'guess' };
  folders: AnalysisFolder[];
  volumes: string[];
  variables: AnalysisVariable[];
  labels?: { name?: string; webPort?: number };
  warnings: AnalysisIssue[];
  errors: AnalysisIssue[];
}

/** A variable of `.env`. A masked secret keeps the value Yard already has; `generate` asks for a random one. */
export interface EnvEntry {
  name: string;
  value: string;
  secret: boolean;
  generate: boolean;
  masked: boolean;
}

export interface ContainerForm {
  name: string;
  image: string;
  ports: { host: number; container: number; proto: 'tcp' | 'udp' }[];
  folders: { path: string; target: string; readOnly: boolean }[];
  env: { name: string; value: string; secret: boolean; generate: boolean }[];
  restart: string;
  memLimit?: string;
  cpus?: number;
  gpu: boolean;
  devices: string[];
}

interface AnalyzeRequest {
  compose?: string;
  container?: ContainerForm;
  env: EnvEntry[];
  slug?: string;
  /** The name typed for a new app: its slug sets the app's directory in the analysis. */
  name?: string;
}

interface AnalyzeResponse {
  compose: string;
  analysis: Analysis;
}

/** An app as the deploy endpoints return it; `state` is the last deploy, not what Docker runs. */
interface ManagedApp {
  slug: string;
  name: string;
  source: 'compose' | 'single' | 'adopted';
  state: 'deploying' | 'deployed' | 'failed' | 'removing';
  project: string;
  dir: string;
  webPort: number;
  icon: string;
  pinned: boolean;
  updatePolicy: string;
  lastJob: string;
  secrets: string[];
}

interface CreateRequest {
  name?: string;
  slug?: string;
  compose?: string;
  container?: ContainerForm;
  env: EnvEntry[];
  folders: string[];
  icon?: string;
}

interface DeployResponse {
  app: ManagedApp;
  job: { id: string };
  analysis: Analysis;
  generated: string[];
}

interface ComposeFile {
  app: ManagedApp;
  compose: string;
  env: { name: string; value: string; secret: boolean; masked: boolean }[];
  analysis: Analysis;
}

export type AppAction = 'start' | 'stop' | 'restart' | 'recreate';

interface ActionResponse {
  jobId: string;
  kind: string;
  resource: string;
}

export type AdoptMode = 'copy' | 'link';

export async function analyzeCompose(request: AnalyzeRequest, signal?: AbortSignal): Promise<AnalyzeResponse> {
  return pb.send<AnalyzeResponse>('/api/yard/apps/analyze', { method: 'POST', body: request, signal });
}

export async function createApp(request: CreateRequest): Promise<DeployResponse> {
  return pb.send<DeployResponse>('/api/yard/apps', { method: 'POST', body: request });
}

export async function getCompose(slug: string): Promise<ComposeFile> {
  return pb.send<ComposeFile>(`/api/yard/apps/${encodeURIComponent(slug)}/compose`, { method: 'GET' });
}

export async function saveCompose(slug: string, body: { compose: string; env: EnvEntry[]; folders: string[] }): Promise<DeployResponse> {
  return pb.send<DeployResponse>(`/api/yard/apps/${encodeURIComponent(slug)}/compose`, { method: 'PUT', body });
}

/** Removes an app. Deleting its data needs the slug typed in `confirm`. */
export async function removeApp(slug: string, options: { deleteData: boolean; confirm: string }): Promise<{ job: { id: string } }> {
  return pb.send<{ job: { id: string } }>(`/api/yard/apps/${encodeURIComponent(slug)}`, { method: 'DELETE', body: options });
}

export async function adoptApp(body: { project: string; mode: AdoptMode; name?: string; slug?: string }): Promise<{ app: ManagedApp; analysis: Analysis }> {
  return pb.send<{ app: ManagedApp; analysis: Analysis }>('/api/yard/apps/adopt', { method: 'POST', body });
}

export async function runAppAction(slug: string, action: AppAction): Promise<ActionResponse> {
  return pb.send<ActionResponse>(`/api/yard/apps/${encodeURIComponent(slug)}/${action}`, { method: 'POST' });
}

/** A 422 carries the analysis so the editor can mark lines even when create or save refuse. */
export function analysisOf(error: unknown): Analysis | null {
  if (!(error instanceof ClientResponseError) || error.status !== 422) return null;
  const analysis = (error.response as { analysis?: Analysis }).analysis;
  return analysis ?? null;
}
