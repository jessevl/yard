/**
 * @file portGroups.test.ts
 * @description Ports by purpose: only an app's own port open to the whole network is "Worth a look"; known services are grouped by what they are for; both address families merge into one line; ports that only this box can reach fold into their own group.
 */
import { describe, expect, it } from 'vitest';
import type { ListeningPort } from '@/api';
import { groupPorts, isRisky } from './portGroups';

const p = (port: number, extra: Partial<ListeningPort> = {}): ListeningPort => ({ protocol: 'tcp', address: '0.0.0.0', port, public: true, ...extra });

describe('groupPorts', () => {
  it('flags Jellyfin’s published port and nothing else', () => {
    const groups = groupPorts([p(8096, { process: 'docker-proxy', container: 'jf', app: 'jellyfin' }), p(80, { process: 'caddy' }), p(443, { process: 'caddy' }), p(445, { process: 'smbd' }), p(22, { process: 'sshd' }), p(41641, { protocol: 'udp', process: 'tailscaled' }), p(7080, { address: '127.0.0.1', public: false, process: 'yard' })]);
    expect(groups.map((g) => g.id)).toEqual(['look', 'yours', 'self']);
    expect(groups[0]?.lines.map((l) => l.title)).toEqual(['jellyfin, directly']);
    expect(groups[1]?.lines.map((l) => [l.ports, l.title])).toEqual([['22', 'SSH'], ['80 · 443', 'Your routes'], ['445', 'File sharing'], ['41641/udp', 'Tailscale']]);
    expect(groups[2]?.lines[0]?.note).toBe('Only this box');
  });

  it('merges both address families and keeps unknown public services calm', () => {
    const groups = groupPorts([p(445, { process: 'smbd' }), p(445, { protocol: 'tcp6' as never, address: '::', process: 'smbd' }), p(9999, { process: 'mystery' })]);
    expect(groups[0]?.lines[0]?.keys).toHaveLength(2);
    expect(groups.find((g) => g.id === 'other')?.lines[0]).toMatchObject({ title: 'mystery', note: 'Open to your network' });
    expect(groups.some((g) => g.id === 'look')).toBe(false);
  });

  it('does not flag an app’s port that only this box can reach', () => {
    expect(isRisky(p(5432, { public: false, app: 'immich', container: 'db' }))).toBe(false);
    expect(isRisky(p(8096, { app: 'jellyfin', process: 'docker-proxy' }))).toBe(true);
  });
});
