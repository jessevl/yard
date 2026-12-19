/**
 * @file settingsApi.ts
 * @description The Settings tab's view of a compose file (contract: docs/api/apps.md, "POST /api/yard/apps/settings"): the fields of each service (restart policy, limits, ports, folders, devices, yard.* labels, environment) and the compose text after a change to some of them. The server only transforms the text; saving still goes through the compose save. A secret's value never comes back.
 * Used by: the Settings tab, through `@/api`.
 */
import { pb } from './client';

export interface PortSetting {
  ip?: string;
  host?: string;
  container: string;
  proto: 'tcp' | 'udp';
}

export interface FolderSetting {
  source: string;
  target: string;
  readOnly: boolean;
  kind: 'bind' | 'volume';
}

export interface LabelSetting {
  key: string;
  value: string;
}

export interface EnvSetting {
  name: string;
  value: string;
  secret: boolean;
  masked: boolean;
  /** The variable (in .env) the entry points at. */
  ref?: string;
}

export interface ServiceSettings {
  name: string;
  image?: string;
  restart: string;
  memLimit: string;
  cpus: string;
  ports: PortSetting[];
  folders: FolderSetting[];
  devices: string[];
  labels: LabelSetting[];
  env: EnvSetting[];
  gpu: boolean;
  /** Entries in a form the tab does not edit; they are kept as they are. */
  locked: number;
}

export interface EnvChange {
  name: string;
  keep?: boolean;
  value?: string;
  generate?: boolean;
}

/** Fields left out stay as they are; an empty string or list removes the setting. */
export interface SettingsChange {
  service: string;
  restart?: string;
  memLimit?: string;
  cpus?: string;
  ports?: PortSetting[];
  folders?: FolderSetting[];
  devices?: string[];
  labels?: LabelSetting[];
  env?: EnvChange[];
}

interface VariableSet {
  name: string;
  value?: string;
  generate?: boolean;
}

export interface SettingsResult {
  compose: string;
  services: ServiceSettings[];
  variables: VariableSet[];
  /** The whole file was written again in Yard's layout because a changed service could not be edited in place. */
  reformatted?: boolean;
}

export async function applySettings(compose: string, changes: SettingsChange[] = []): Promise<SettingsResult> {
  return pb.send<SettingsResult>('/api/yard/apps/settings', { method: 'POST', body: { compose, changes } });
}
