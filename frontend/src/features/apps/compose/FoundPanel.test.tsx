/**
 * @file FoundPanel.test.tsx
 * @description At deploy time each folder says which disk it lands on (the longest mount prefix), that disk's use and free space, and its backup outlook: "Not in a backup yet" unless the map says a backed up folder holds it.
 */
import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Analysis, Disk, StorageMap } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { FoundPanel } from './FoundPanel';

const api = vi.hoisted(() => ({ listDisks: vi.fn(), getStorageMap: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const disk = (patch: Partial<Disk>) => ({ attached: true, new: false, ...patch }) as Disk;
const disks = [
  disk({ serial: 'SYS', name: 'system', role: 'system', use: ['apps'], mount: '/', usage: { used: 190e9, size: 500e9 } }),
  disk({ serial: 'D1', name: 'data1', role: 'data', use: ['files'], mount: '/mnt/data1', usage: { used: 3e12, size: 8e12 } }),
];
const map: StorageMap = {
  summary: { sentence: '', worst: 'covered' },
  disks: [{ serial: 'D1', name: 'data1', role: 'data', use: ['files'], bytes: 8e12, free: 5e12, attached: true, mounted: true, ifLost: '', parts: [{ kind: 'share', ref: 'family', label: 'Family share', apps: [], path: '/mnt/data1/family', bytes: 1e9, backup: { state: 'covered', jobs: ['Daily'], last: null } }] }],
};

const analysis = {
  valid: true, services: [], ports: [], webPort: null, volumes: [], variables: [], warnings: [], errors: [],
  folders: [
    { path: '/mnt/data1/family/photos', services: ['app'], targets: ['/photos'], kind: 'folder', exists: false, create: true },
    { path: '/mnt/data1/new', services: ['app'], targets: ['/new'], kind: 'folder', exists: false, create: true },
    { path: '/srv/yard/apps/wiki/data', services: ['app'], targets: ['/data'], kind: 'folder', exists: false, create: true },
  ],
} as unknown as Analysis;

beforeEach(() => {
  vi.clearAllMocks();
  api.listDisks.mockResolvedValue({ disks, summary: { used: 0, size: 0, disks: 2, new: 0 }, smartMissing: false, checkedAt: '' });
  api.getStorageMap.mockResolvedValue(map);
  useDisksStore.setState({ list: null });
  useStorageMapStore.setState({ map: null });
});

describe('FoundPanel folder placement', () => {
  it('says the disk, its use, its free space and the backup outlook, one line per folder', async () => {
    render(<FoundPanel analysis={analysis} analyzing={false} analyzeError={null} edits={{}} base={[]} onEdit={() => undefined} onReveal={() => undefined} />);
    expect(await screen.findAllByTestId('folder-placement')).toHaveLength(3);
    const lines = screen.getAllByTestId('folder-placement').map((n) => n.textContent);
    await vi.waitFor(() => expect(screen.getAllByTestId('folder-placement')[0]?.textContent).toContain('Inside Family share'));
    expect(lines[1]).toBe('On data1 (Files), 5 TB free. Not in a backup yet.');
    expect(lines[2]).toBe('On system (App data), 310 GB free. Not in a backup yet.');
    expect(screen.getAllByTestId('folder-placement')[0]?.textContent).toBe('On data1 (Files), 5 TB free. Inside Family share, backed up by Daily.');
  });

  it('links a taken port to the ports in use', () => {
    const taken: Analysis = { ...analysis, warnings: [{ code: 'port-in-use', message: 'web publishes port 8080, which Portainer already uses.', line: 5 }] };
    render(<FoundPanel analysis={taken} analyzing={false} analyzeError={null} edits={{}} base={[]} onEdit={() => undefined} onReveal={() => undefined} />);
    expect(screen.getByRole('link', { name: 'See ports in use' })).toHaveAttribute('href', '/network/interfaces');
  });
});
