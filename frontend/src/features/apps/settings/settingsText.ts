/**
 * @file settingsText.ts
 * @description The Settings tab's rows and what they send: an environment row is a variable of the service in the state the person left it (kept, value replaced, value generated, or new), and becomes the change the server understands; port and folder rows drop the ones still empty. Pure, so the rule "a masked secret is only ever kept, replaced or generated" is tested.
 * Used by: ServiceSettingsCard.
 */
import type { EnvChange, EnvSetting, FolderSetting, PortSetting } from '@/api';

export type SecretMode = 'keep' | 'replace' | 'generate';

export interface EnvRow {
  name: string;
  value: string;
  secret: boolean;
  /** The server holds a value that was not sent to the browser. */
  masked: boolean;
  ref?: string;
  isNew: boolean;
  mode: SecretMode;
}

/** The `secret` rule the server uses (internal/compose IsSecretName), so a new row says up front what it will be. */
export function isSecretName(name: string): boolean {
  const up = name.toUpperCase();
  if (['_FILE', '_PATH', '_DIR', '_URL', '_NAME', '_USER', '_USERNAME', '_ENABLED'].some((s) => up.endsWith(s))) return false;
  return /(KEY|SECRET|TOKEN|PASS|SALT)/i.test(name);
}

export function rowsOf(env: readonly EnvSetting[]): EnvRow[] {
  return env.map((e) => ({ name: e.name, value: e.value, secret: e.secret, masked: e.masked, ref: e.ref, isNew: false, mode: 'keep' }));
}

export const newEnvRow = (): EnvRow => ({ name: '', value: '', secret: false, masked: false, isNew: true, mode: 'replace' });

/** The rows to send now: a row still being typed (no name, or a secret waiting for its value) is left out, and an existing secret whose Replace has no value yet is kept as it is rather than removed. */
export function sendableRows(rows: readonly EnvRow[]): EnvRow[] {
  return rows.flatMap((row) => {
    const name = row.name.trim();
    if (name === '') return [];
    const secret = row.isNew ? isSecretName(name) : row.secret;
    if (secret && row.mode === 'replace' && row.value === '') return row.isNew ? [] : [{ ...row, mode: 'keep' as const }];
    return [row];
  });
}

/** The environment the service should have: rows without a name are dropped; the rest become changes. */
export function envChangesOf(rows: readonly EnvRow[]): EnvChange[] {
  const out: EnvChange[] = [];
  for (const row of rows) {
    const name = row.name.trim();
    if (name === '') continue;
    const secret = row.isNew ? isSecretName(name) : row.secret;
    if (!secret) out.push({ name, value: row.value });
    else if (!row.isNew && row.mode === 'keep') out.push({ name, keep: true });
    else if (row.mode === 'generate') out.push({ name, generate: true });
    else out.push({ name, value: row.value });
  }
  return out;
}

/** Ports with a container port; a half-typed row waits until it has one. */
export function completePorts(rows: readonly PortSetting[]): PortSetting[] {
  return rows.filter((p) => p.container.trim() !== '').map((p) => ({ ...p, container: p.container.trim(), host: p.host?.trim() || undefined, ip: p.ip?.trim() || undefined }));
}

/** Folders with both sides typed. */
export function completeFolders(rows: readonly FolderSetting[]): FolderSetting[] {
  return rows.filter((f) => f.source.trim() !== '' && f.target.trim() !== '').map((f) => ({ ...f, source: f.source.trim(), target: f.target.trim() }));
}

/** A memory size as the person may type it ("512M", "2 GB") in the form the file wants ("512m", "2g"). */
export function normalizeMemory(text: string): string {
  const t = text.trim().replace(/\s+/g, '');
  const m = /^([0-9]+(?:\.[0-9]+)?)([kmgKMG])[bB]?$/.exec(t);
  return m ? `${m[1]}${m[2]?.toLowerCase()}` : t;
}
