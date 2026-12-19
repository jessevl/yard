/**
 * @file DisksCard.test.tsx
 * @description The Overview's Disks card ends with the storage map's sentence, with an icon and word, and a "See backups" link only when something is not backed up.
 */
import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { StorageMap } from '@/api';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { DisksCard } from './OverviewCards';

const api = vi.hoisted(() => ({ listDisks: vi.fn(), getStorageMap: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));

const map = (worst: StorageMap['summary']['worst'], sentence: string): StorageMap => ({ disks: [], summary: { sentence, worst } });

beforeEach(() => {
  vi.clearAllMocks();
  api.listDisks.mockResolvedValue({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 }, smartMissing: false, checkedAt: '' });
  useDisksStore.setState({ list: null });
  useStorageMapStore.setState({ map: null });
});

describe('DisksCard', () => {
  it('says what is not backed up and links to Backups', async () => {
    api.getStorageMap.mockResolvedValue(map('uncovered', 'Harbour’s files are not backed up.'));
    render(<DisksCard storage={null} />);
    expect(await screen.findByText('Harbour’s files are not backed up.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'See backups' })).toHaveAttribute('href', '/backups');
  });

  it('has no link when everything that matters is backed up', async () => {
    api.getStorageMap.mockResolvedValue(map('covered', 'Everything that matters is backed up.'));
    render(<DisksCard storage={null} />);
    expect(await screen.findByText('Everything that matters is backed up.')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'See backups' })).toBeNull();
  });
});
