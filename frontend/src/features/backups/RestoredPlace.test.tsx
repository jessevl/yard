/**
 * @file RestoredPlace.test.tsx
 * @description The finished line of a restore into a folder: the new folder named inside the Yard folder it landed in, its path, and for a shared folder the Windows and Mac addresses extended by the folders below the share; a place Yard has no folder for is just named.
 */
import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { dataDisk, mapOf, systemDisk } from '@/features/apps/storage/storageFixtures';
import type { Share } from '@/api';
import { useSharesStore } from '@/stores/sharesStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { RestoredPlace } from './RestoredPlace';

const api = vi.hoisted(() => ({ getStorageMap: vi.fn(), listShares: vi.fn(), getShareOptions: vi.fn(), subscribeTopic: vi.fn(() => () => undefined) }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const map = mapOf(systemDisk, dataDisk);
const photos = { id: 's1', name: 'Photos', folderPath: '/mnt/data1/Photos', paths: { windows: '\\\\orchard\\Photos', mac: 'smb://orchard.local/Photos' } } as unknown as Share;

beforeEach(() => {
  api.getStorageMap.mockResolvedValue(map);
  api.listShares.mockResolvedValue({ shares: [photos], status: null });
  api.getShareOptions.mockResolvedValue({ folders: [], people: [] });
  useStorageMapStore.setState({ map, error: null });
  useSharesStore.setState({ shares: [photos], loaded: true });
});

describe('RestoredPlace', () => {
  it('names the folder, where it is, and how to open it on the network when it is shared', () => {
    render(<RestoredPlace target="/mnt/data1/Photos/2024/Restored 8 Dec 2026" />);
    const box = screen.getByTestId('restored-place');
    expect(box).toHaveTextContent('Your files are in the folder Restored 8 Dec 2026, inside Photos › 2024 on data1.');
    expect(box).toHaveTextContent('/mnt/data1/Photos/2024/Restored 8 Dec 2026');
    expect(box).toHaveTextContent('shared on your network as Photos');
    expect(box).toHaveTextContent('\\\\orchard\\Photos\\2024\\Restored 8 Dec 2026');
    expect(box).toHaveTextContent('smb://orchard.local/Photos/2024/Restored 8 Dec 2026');
  });

  it('says only where a place is when Yard has no folder or share for it', () => {
    useSharesStore.setState({ shares: [], loaded: true });
    render(<RestoredPlace target="/media/usb/restore" />);
    const box = screen.getByTestId('restored-place');
    expect(box).toHaveTextContent('Your files are in the folder restore.');
    expect(box).not.toHaveTextContent('shared on your network');
  });
});
