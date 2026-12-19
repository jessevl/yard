/**
 * @file FolderPermissions.test.tsx
 * @description The folder-permissions note: it shows only when the folder belongs to someone else, changes nothing on the first click, and starts the make-writable job on the second.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { FolderPermissions } from './FolderPermissions';

vi.mock('@/lib/useJob', () => ({ useJob: () => ({ job: undefined, lines: [] }) }));

const SHARE = {
  id: 's1', name: 'Media', folder: 'f1', folderName: 'Media', folderPath: '/mnt/data/Media', guests: false, recycleDays: 0, browseable: true, timeMachine: false, tmQuotaGB: 0,
  access: [], paths: { windows: '', mac: '' }, sizeBytes: null, flags: [], problem: '', permissions: 'needsFix',
} as api.Share;

beforeEach(() => vi.restoreAllMocks());

describe('FolderPermissions', () => {
  it('asks before it does anything, then starts the job', async () => {
    const start = vi.spyOn(api, 'makeShareWritable').mockResolvedValue({ jobId: 'j1' });
    render(<FolderPermissions share={SHARE} />);
    expect(screen.getByText(/belong to someone else/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Make it writable for the share' }));
    expect(start).not.toHaveBeenCalled();
    expect(screen.getByText(/cannot be undone/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Yes, make it writable' }));
    await waitFor(() => expect(start).toHaveBeenCalledWith('s1'));
  });

  it('can be cancelled without a call', () => {
    const start = vi.spyOn(api, 'makeShareWritable').mockResolvedValue({ jobId: 'j1' });
    render(<FolderPermissions share={SHARE} />);
    fireEvent.click(screen.getByRole('button', { name: 'Make it writable for the share' }));
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(start).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Make it writable for the share' })).toBeInTheDocument();
  });
});
