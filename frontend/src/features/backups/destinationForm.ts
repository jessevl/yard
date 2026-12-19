/**
 * @file destinationForm.ts
 * @description The destination dialog's draft: local folder, USB disk, S3-compatible storage, SFTP or Azure Blob Storage. Builds the request body (`config`, `credentials`, optional `repoPassword`), says what is missing before sending, and on an edit leaves empty secrets out so the stored ones stay.
 * Used by: DestinationDialog.
 */
import type { Destination, DestinationInput, DestinationKind } from '@/api';
import { azureAddress, azureConfig, azureCredentials, azureProblem, emptyAzure, type AzureAuth, type AzureDraft } from '@/lib/azureForm';

export interface DestinationDraft extends AzureDraft {
  /** The kind of key or token already saved on the destination being changed ('' for a new one). Never the secret itself. */
  savedAuth: AzureAuth | '';
  kind: DestinationKind;
  name: string;
  path: string;
  diskSerial: string;
  diskLabel: string;
  subdir: string;
  endpoint: string;
  bucket: string;
  region: string;
  prefix: string;
  accessKey: string;
  secretKey: string;
  host: string;
  port: string;
  user: string;
  remotePath: string;
  privateKey: string;
  repoPassword: string;
}

export const KIND_LABEL: Record<DestinationKind, string> = { local: 'Folder on this server', usb: 'USB disk', s3: 'S3-compatible storage', sftp: 'SFTP server', azure: 'Azure Blob Storage' };

export function emptyDestination(kind: DestinationKind = 'usb'): DestinationDraft {
  return { kind, name: '', path: '', diskSerial: '', diskLabel: '', subdir: 'yard-backup', endpoint: '', bucket: '', region: '', prefix: 'yard', accessKey: '', secretKey: '', host: '', port: '22', user: '', remotePath: '', privateKey: '', repoPassword: '', ...emptyAzure(), savedAuth: '' };
}

export function draftOfDestination(d: Destination): DestinationDraft {
  const c = d.config;
  return {
    ...emptyDestination(d.kind),
    name: d.name,
    path: c.path ?? '',
    diskSerial: c.diskSerial ?? '',
    diskLabel: c.diskLabel ?? '',
    subdir: c.subdir ?? 'yard-backup',
    endpoint: c.endpoint ?? '',
    bucket: c.bucket ?? '',
    region: c.region ?? '',
    prefix: c.prefix ?? '',
    host: c.host ?? '',
    port: String(c.port ?? 22),
    user: c.user ?? '',
    remotePath: c.remotePath ?? '',
    account: c.account ?? '',
    container: c.container ?? '',
    folder: c.folder ?? '',
    endpointSuffix: c.endpointSuffix ?? '',
    customEndpoint: c.customEndpoint ?? false,
    azureAuth: c.auth ?? 'key',
    savedAuth: d.kind === 'azure' ? (c.auth ?? 'key') : '',
  };
}

/** What is missing, in a sentence; null when the form can be sent. `editing` allows empty secrets (the stored ones stay). */
export function destinationProblem(d: DestinationDraft, editing: boolean): string | null {
  if (!d.name.trim()) return 'Give this destination a name.';
  if (d.kind === 'local') {
    if (!d.path.startsWith('/')) return 'Enter the full path of the folder, starting with /.';
    if (d.path === '/srv/yard' || d.path.startsWith('/srv/yard/')) return 'Choose a folder outside /srv/yard, where Yard keeps its own files.';
  }
  if (d.kind === 'usb' && !d.diskSerial) return 'Choose the backup disk.';
  if (d.kind === 's3') {
    if (!d.endpoint.startsWith('https://')) return 'The endpoint must start with https://.';
    if (!d.bucket.trim()) return 'Enter the bucket name.';
    if (!editing && (!d.accessKey || !d.secretKey)) return 'Enter the access key and the secret key.';
  }
  if (d.kind === 'sftp') {
    if (!d.host.trim() || !d.user.trim()) return 'Enter the server and the user name.';
    if (!/^\d+$/.test(d.port) || Number(d.port) < 1 || Number(d.port) > 65535) return 'The port is a number from 1 to 65535.';
    if (!d.remotePath.startsWith('/')) return 'Enter the full path on the server, starting with /.';
    if (!editing && !d.privateKey.trim()) return 'Paste the private key Yard signs in with.';
  }
  if (d.kind === 'azure') return azureProblem(d, editing && d.savedAuth === d.azureAuth);
  return null;
}

/** Where a destination points, in one line, for the Check step: the folder, the disk and its folder, bucket at endpoint, user at server. */
export function destinationAddress(d: DestinationDraft, diskName: string): string {
  switch (d.kind) {
    case 'local':
      return d.path.trim();
    case 'usb':
      return d.diskSerial ? `${diskName || d.diskLabel || d.diskSerial}${d.subdir ? ` / ${d.subdir}` : ''}` : '';
    case 's3':
      return d.bucket.trim() && d.endpoint.trim() ? `${d.bucket.trim()} at ${d.endpoint.trim()}` : d.endpoint.trim();
    case 'sftp':
      return d.host.trim() ? `${d.user.trim() ? `${d.user.trim()}@` : ''}${d.host.trim()}:${d.remotePath.trim()}` : '';
    case 'azure':
      return azureAddress(d);
  }
}

export function destinationInput(d: DestinationDraft, editing: boolean): DestinationInput {
  const base = { name: d.name.trim(), ...(editing ? {} : { kind: d.kind }) };
  const password = d.repoPassword ? { repoPassword: d.repoPassword } : {};
  switch (d.kind) {
    case 'local':
      return { ...base, config: { path: d.path.trim() }, ...password };
    case 'usb':
      return { ...base, config: { diskSerial: d.diskSerial, diskLabel: d.diskLabel, subdir: d.subdir.trim() || 'yard-backup' }, ...password };
    case 's3':
      return {
        ...base,
        config: { endpoint: d.endpoint.trim(), bucket: d.bucket.trim(), region: d.region.trim(), prefix: d.prefix.trim() },
        credentials: { accessKey: d.accessKey, secretKey: d.secretKey },
        ...password,
      };
    case 'sftp':
      return { ...base, config: { host: d.host.trim(), port: Number(d.port), user: d.user.trim(), remotePath: d.remotePath.trim() }, credentials: { privateKey: d.privateKey }, ...password };
    case 'azure':
      return { ...base, config: azureConfig(d), credentials: azureCredentials(d), ...password };
  }
}
