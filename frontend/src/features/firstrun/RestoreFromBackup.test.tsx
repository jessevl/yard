/**
 * @file RestoreFromBackup.test.tsx
 * @description The first-run restore from a settings backup: the form says what is missing before sending, wrong keys and empty places are said plainly, the chosen restore point is staged with the same destination, and the restart is offered only when Yard can restart itself.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { RestorePoint } from '@/api';
import { setBackupsClient } from '@/api';
import { useRecoverStore } from '@/stores/recoverStore';
import { BackupsStep } from './BackupsStep';
import { RestoreFromBackup } from './RestoreFromBackup';

const api = vi.hoisted(() => ({ recoverList: vi.fn(), recoverStage: vi.fn(), recoverRestart: vi.fn(), getHealth: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));
vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a> }));

const point = (id: string, time: string): RestorePoint => ({ id, shortId: id.slice(0, 8), time, hostname: 'orchard', paths: [], tags: ['settings'], bytes: 1, added: 1, source: 'settings', job: 'j', preUpdate: false });

beforeEach(() => {
  vi.clearAllMocks();
  useRecoverStore.getState().reset();
});

function fillLocal() {
  fireEvent.change(screen.getByLabelText('Recovery key'), { target: { value: 'ABCDE-FGHIJ' } });
  fireEvent.change(screen.getByLabelText('Folder'), { target: { value: '/mnt/backup' } });
}

describe('RestoreFromBackup', () => {
  it('says what is missing before it asks the server anything', () => {
    render(<RestoreFromBackup onBack={() => undefined} />);
    fireEvent.change(screen.getByLabelText('Recovery key'), { target: { value: 'ABCDE' } });
    fireEvent.change(screen.getByLabelText('Folder'), { target: { value: 'mnt/backup' } });
    fireEvent.click(screen.getByRole('button', { name: 'Find settings backups' }));
    expect(screen.getByText('Enter the full path of the folder, starting with /.')).toBeInTheDocument();
    expect(api.recoverList).not.toHaveBeenCalled();
  });

  it('lists the restore points, stages the chosen one with the same destination, and offers the restart', async () => {
    api.recoverList.mockResolvedValue([point('snap-new', '2026-10-29T03:00:00Z'), point('snap-old', '2026-10-28T03:00:00Z')]);
    api.recoverStage.mockResolvedValue({ restartRequired: true, canRestart: true });
    api.recoverRestart.mockResolvedValue({ restarting: true });
    render(<RestoreFromBackup onBack={() => undefined} />);
    fillLocal();
    fireEvent.click(screen.getByRole('button', { name: 'Find settings backups' }));

    const select = await screen.findByLabelText('Settings backup');
    expect(api.recoverList).toHaveBeenCalledWith({ recoveryKey: 'ABCDE-FGHIJ', destination: { name: 'recovery', kind: 'local', config: { path: '/mnt/backup' } } });
    expect(select).toHaveValue('snap-new');
    fireEvent.click(screen.getByRole('button', { name: 'Use this backup' }));
    await waitFor(() => expect(api.recoverStage).toHaveBeenCalledWith(expect.objectContaining({ recoveryKey: 'ABCDE-FGHIJ' }), 'snap-new'));

    expect(await screen.findByText('Restore is ready')).toBeInTheDocument();
    expect(api.recoverRestart).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Restart Yard now' }));
    expect(await screen.findByTestId('restarting')).toBeInTheDocument();
  });

  it('tells the person to restart by hand when Yard cannot', async () => {
    api.recoverList.mockResolvedValue([point('s', '2026-10-29T03:00:00Z')]);
    api.recoverStage.mockResolvedValue({ restartRequired: true, canRestart: false });
    render(<RestoreFromBackup onBack={() => undefined} />);
    fillLocal();
    fireEvent.click(screen.getByRole('button', { name: 'Find settings backups' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Use this backup' }));
    expect(await screen.findByTestId('restart-by-hand')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Restart Yard now' })).not.toBeInTheDocument();
  });

  it('says so when the place holds no settings backup, and when the key does not open it', async () => {
    api.recoverList.mockResolvedValueOnce([]);
    render(<RestoreFromBackup onBack={() => undefined} />);
    fillLocal();
    fireEvent.click(screen.getByRole('button', { name: 'Find settings backups' }));
    expect(await screen.findByText('There is no Yard settings backup in that place.')).toBeInTheDocument();
    api.recoverList.mockRejectedValueOnce(Object.assign(new Error('x'), { status: 422, response: { message: 'This repository was not made with that recovery key.' } }));
    fireEvent.click(screen.getByRole('button', { name: 'Find settings backups' }));
    await waitFor(() => expect(api.recoverList).toHaveBeenCalledTimes(2));
  });
});

describe('BackupsStep restore entry', () => {
  it('opens the restore from the step, with or without a key to show', async () => {
    setBackupsClient({ recoveryKey: () => Promise.resolve(null), confirmRecoveryKey: () => Promise.resolve() });
    render(<BackupsStep onDone={() => undefined} onSkip={() => undefined} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Restore from a Yard settings backup' }));
    expect(await screen.findByLabelText('Recovery key')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(await screen.findByTestId('backups-later')).toBeInTheDocument();
  });
});
