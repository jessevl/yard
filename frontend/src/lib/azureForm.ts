/**
 * @file azureForm.ts
 * @description The Azure Blob Storage fields of a backup destination, shared by the destination dialog and the first-run restore: the draft, what is missing or wrong in a sentence (the same checks the server makes, so a typo is caught before anything is sent), and the `config` and `credentials` of the request. The account key and the SAS token are a choice of one, never two fields to guess between, and a saved one is never read back.
 * Used by: the destination dialog (features/backups), the first-run restore (features/firstrun) and the AzureFields form part.
 */
import type { DestinationConfig, DestinationCredentials } from '@/api';

export type AzureAuth = 'key' | 'sas';

export interface AzureDraft {
  account: string;
  container: string;
  folder: string;
  azureAuth: AzureAuth;
  accountKey: string;
  sasToken: string;
  /** Only for another Azure cloud (China, Government, Azure Stack); empty means core.windows.net. */
  endpointSuffix: string;
  /** The person confirmed that a suffix that is not one of Azure's own is meant (the key or token is sent there). */
  customEndpoint: boolean;
}

/** The suffixes of Microsoft's own clouds; any other one needs the custom endpoint confirmation. */
const KNOWN_SUFFIXES = ['core.windows.net', 'core.chinacloudapi.cn', 'core.usgovcloudapi.net'];

/** True when the suffix is set and is not one of Azure's own, so the confirmation is needed. */
export function isCustomSuffix(suffix: string): boolean {
  const s = suffix.trim().toLowerCase();
  return s !== '' && !KNOWN_SUFFIXES.includes(s);
}

export function emptyAzure(): AzureDraft {
  return { account: '', container: '', folder: '', azureAuth: 'key', accountKey: '', sasToken: '', endpointSuffix: '', customEndpoint: false };
}

const ACCOUNT = /^[a-z0-9]{3,24}$/;
const CONTAINER = /^[a-z0-9]+(-[a-z0-9]+)*$/;
const FOLDER_PART = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
const SUFFIX = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/;
const BASE64 = /^[A-Za-z0-9+/]{20,}={0,2}$/;

function folderOk(folder: string): boolean {
  const f = folder.trim().replace(/^\/+|\/+$/g, '');
  return f === '' || (f.length <= 200 && f.split('/').every((p) => p !== '.' && p !== '..' && FOLDER_PART.test(p)));
}

function suffixOk(suffix: string): boolean {
  const [host, port, ...more] = suffix.trim().toLowerCase().split(':');
  if (more.length > 0 || !host || !SUFFIX.test(host)) return false;
  return port === undefined || (/^\d{1,5}$/.test(port) && Number(port) >= 1 && Number(port) <= 65535);
}

/** What is missing or wrong, in a sentence; null when the Azure part can be sent. `keepSecret` means a saved key or token stays, so an empty field is fine. */
export function azureProblem(d: AzureDraft, keepSecret: boolean): string | null {
  if (!ACCOUNT.test(d.account.trim())) return 'The storage account name has 3 to 24 lower-case letters and digits.';
  const container = d.container.trim();
  if (container.length < 3 || container.length > 63 || !CONTAINER.test(container)) return 'The container name has 3 to 63 lower-case letters, digits and single hyphens.';
  if (!folderOk(d.folder)) return 'The folder inside the container is a path like yard/home: letters, digits, dot, hyphen and underscore, no spaces.';
  if (d.endpointSuffix.trim() && !suffixOk(d.endpointSuffix)) return 'The endpoint suffix is the cloud’s domain, for example core.chinacloudapi.cn.';
  if (isCustomSuffix(d.endpointSuffix) && !d.customEndpoint) return 'That endpoint suffix is not one of Azure’s. Confirm it as a custom endpoint, or clear it.';
  if (d.azureAuth === 'key') {
    const key = d.accountKey.trim();
    if (!key) return keepSecret ? null : 'Enter the account key.';
    if (!BASE64.test(key)) return 'The account key does not look right. Copy it whole from the Azure portal.';
  } else {
    const sas = d.sasToken.trim().replace(/^\?/, '');
    if (!sas) return keepSecret ? null : 'Paste the SAS token.';
    if (/\s/.test(sas) || sas.includes('://') || !/(^|&)sv=/.test(sas) || !/(^|&)sig=/.test(sas)) return 'The SAS token is the text that starts with sv= (the part after the ? of a SAS URL), without spaces.';
  }
  return null;
}

export function azureConfig(d: AzureDraft): DestinationConfig {
  const suffix = d.endpointSuffix.trim().toLowerCase();
  return {
    account: d.account.trim(),
    container: d.container.trim(),
    folder: d.folder.trim().replace(/^\/+|\/+$/g, ''),
    ...(suffix && suffix !== 'core.windows.net' ? { endpointSuffix: suffix } : {}),
    ...(isCustomSuffix(suffix) && d.customEndpoint ? { customEndpoint: true } : {}),
  };
}

/** The chosen credential only; none when its field is empty, which on an edit keeps the stored one. */
export function azureCredentials(d: AzureDraft): DestinationCredentials | undefined {
  if (d.azureAuth === 'key') return d.accountKey.trim() ? { accountKey: d.accountKey.trim() } : undefined;
  return d.sasToken.trim() ? { sasToken: d.sasToken.trim().replace(/^\?/, '') } : undefined;
}

/** Account, container and folder in one line. */
export function azureAddress(d: AzureDraft): string {
  const folder = d.folder.trim().replace(/^\/+|\/+$/g, '');
  return d.account.trim() && d.container.trim() ? [d.account.trim(), d.container.trim(), folder].filter(Boolean).join(' / ') : d.account.trim();
}
