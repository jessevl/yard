/**
 * @file recoverForm.ts
 * @description The first-run "Restore from a Yard settings backup" form: the recovery key and where the backup is (a folder on this server, S3-compatible storage, an SFTP server or Azure Blob Storage). Says what is missing before anything is sent and builds the request the recover endpoints take.
 * Used by: the first-run wizard's restore panel.
 */
import type { DestinationInput, RecoverInput } from '@/api';
import { azureConfig, azureCredentials, azureProblem, emptyAzure, type AzureDraft } from '@/lib/azureForm';

export type RecoverKind = 'local' | 's3' | 'sftp' | 'azure';

export interface RecoverDraft extends AzureDraft {
  recoveryKey: string;
  kind: RecoverKind;
  path: string;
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
}

export function emptyRecoverDraft(): RecoverDraft {
  return { recoveryKey: '', kind: 'local', path: '', endpoint: '', bucket: '', region: '', prefix: 'yard', accessKey: '', secretKey: '', host: '', port: '22', user: '', remotePath: '', privateKey: '', ...emptyAzure() };
}

/** What is missing, in a sentence; null when the form can be sent. */
export function recoverProblem(d: RecoverDraft): string | null {
  if (!d.recoveryKey.trim()) return 'Enter the recovery key from the old server.';
  switch (d.kind) {
    case 'local':
      if (!d.path.startsWith('/')) return 'Enter the full path of the folder, starting with /.';
      return null;
    case 's3':
      if (!d.endpoint.startsWith('https://')) return 'The endpoint must start with https://.';
      if (!d.bucket.trim()) return 'Enter the bucket name.';
      if (!d.accessKey || !d.secretKey) return 'Enter the access key and the secret key.';
      return null;
    case 'sftp':
      if (!d.host.trim() || !d.user.trim()) return 'Enter the server and the user name.';
      if (!/^\d+$/.test(d.port) || Number(d.port) < 1 || Number(d.port) > 65535) return 'The port is a number from 1 to 65535.';
      if (!d.remotePath.startsWith('/')) return 'Enter the full path on the server, starting with /.';
      if (!d.privateKey.trim()) return 'Paste the private key Yard signs in with.';
      return null;
    case 'azure':
      return azureProblem(d, false);
  }
}

function destinationOf(d: RecoverDraft): DestinationInput {
  switch (d.kind) {
    case 'local':
      return { name: 'recovery', kind: 'local', config: { path: d.path.trim() } };
    case 's3':
      return { name: 'recovery', kind: 's3', config: { endpoint: d.endpoint.trim(), bucket: d.bucket.trim(), region: d.region.trim(), prefix: d.prefix.trim() }, credentials: { accessKey: d.accessKey, secretKey: d.secretKey } };
    case 'sftp':
      return { name: 'recovery', kind: 'sftp', config: { host: d.host.trim(), port: Number(d.port), user: d.user.trim(), remotePath: d.remotePath.trim() }, credentials: { privateKey: d.privateKey } };
    case 'azure':
      return { name: 'recovery', kind: 'azure', config: azureConfig(d), credentials: azureCredentials(d) };
  }
}

export function recoverInput(d: RecoverDraft): RecoverInput {
  return { recoveryKey: d.recoveryKey.trim(), destination: destinationOf(d) };
}
