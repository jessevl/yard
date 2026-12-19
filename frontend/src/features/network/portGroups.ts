/**
 * @file portGroups.ts
 * @description Listening ports grouped by purpose for the Connection page: "Worth a look" (an app's own port open to the whole network, so without HTTPS and Yard's sign-in), "Yours" (known services: Yard's proxy, file sharing, SSH, local names, Tailscale, DNS), "Other" (anything else open to the network) and "Only this box" (not reachable from outside). Both address families and several addresses of one service merge into one line.
 * Used by: ConnectionPage.
 */
import type { ListeningPort } from '@/api';

export type PortGroupId = 'look' | 'yours' | 'other' | 'self';

export interface PortLine {
  ports: string;
  title: string;
  note: string;
  /** The app behind it, when a container publishes it. */
  app?: string;
  /** Keys of the ports on this line, for opening one. */
  keys: ListeningPort[];
}

export interface PortGroup {
  id: PortGroupId;
  title: string;
  lines: PortLine[];
}

const BASE = (p: ListeningPort) => p.protocol.replace('6', '');

interface Purpose {
  title: string;
  note: string;
}

function purposeOf(p: ListeningPort): Purpose | null {
  const proc = p.process ?? '';
  if (p.port === 80 || p.port === 443) return { title: 'Your routes', note: 'Yard’s proxy' };
  if (p.port === 445 || p.port === 139 || proc === 'smbd' || proc === 'nmbd') return { title: 'File sharing', note: 'Samba' };
  if (p.port === 22 || proc === 'sshd') return { title: 'SSH', note: 'Remote terminal' };
  if (p.port === 5353 || proc === 'avahi-daemon') return { title: 'Local names', note: '.local on your network' };
  if (p.port === 41641 || proc === 'tailscaled') return { title: 'Tailscale', note: 'Away from home' };
  if (p.port === 53 || proc === 'systemd-resolve' || proc === 'dnsmasq') return { title: 'DNS', note: 'Name lookups' };
  return null;
}

function nameOf(p: ListeningPort): string {
  return p.app ?? (p.process || `Port ${p.port}`);
}

/** An app's own port on every address of the box: a container published it. */
export function isRisky(p: ListeningPort): boolean {
  return p.public && Boolean(p.app) && purposeOf(p) === null;
}

export function groupPorts(ports: readonly ListeningPort[]): PortGroup[] {
  const groups: Record<PortGroupId, Map<string, PortLine>> = { look: new Map(), yours: new Map(), other: new Map(), self: new Map() };
  const add = (id: PortGroupId, title: string, note: string, p: ListeningPort) => {
    const key = `${title}|${note}`;
    const line = groups[id].get(key) ?? { ports: '', title, note, app: p.app, keys: [] };
    const label = `${p.port}${BASE(p) === 'udp' ? '/udp' : ''}`;
    if (!line.ports.split(' · ').includes(label)) line.ports = line.ports ? `${line.ports} · ${label}` : label;
    line.keys.push(p);
    groups[id].set(key, line);
  };
  for (const p of [...ports].sort((a, b) => a.port - b.port)) {
    const purpose = purposeOf(p);
    if (!p.public) add('self', p.app ? nameOf(p) : purpose?.title ?? nameOf(p), 'Only this box', p);
    else if (isRisky(p)) add('look', `${nameOf(p)}, directly`, '', p);
    else if (purpose) add('yours', purpose.title, purpose.note, p);
    else add('other', nameOf(p), 'Open to your network', p);
  }
  const titles: Record<PortGroupId, string> = { look: 'Worth a look', yours: 'Yours', other: 'Other', self: 'Only this box' };
  return (['look', 'yours', 'other', 'self'] as const).filter((id) => groups[id].size > 0).map((id) => ({ id, title: titles[id], lines: [...groups[id].values()] }));
}
