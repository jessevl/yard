/**
 * @file steps.test.tsx
 * @description The wizard's steps: the name is a draft before the account and is saved to the host after it; Disks asks only the disks client, shows the Storage pointer when there is none and needs "erase" typed before formatting a disk with files; Backups says they arrive later until the client has a key.
 */
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setBackupsClient, setDisksClient, type DisksClient, type SetupDisk } from '@/api';
import { useWizardStore } from '@/stores/wizardStore';
import { BackupsStep } from './BackupsStep';
import { DisksStep } from './DisksStep';
import { NameStep } from './NameStep';

vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a> }));

const api = vi.hoisted(() => ({
  getIdentity: vi.fn(),
  saveIdentity: vi.fn(),
  patchWizard: vi.fn(),
}));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), getIdentity: api.getIdentity, saveIdentity: api.saveIdentity, patchWizard: api.patchWizard }));

const steps = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;

beforeEach(() => {
  vi.clearAllMocks();
  sessionStorage.clear();
  useWizardStore.setState({ draft: null, steps: { ...steps }, finished: false, error: null, filesDisk: null });
  api.patchWizard.mockResolvedValue({ finished: false, steps: { ...steps, name: 'done' } });
});

describe('NameStep before the account exists', () => {
  it('keeps the answer as a draft and sends nothing to the host', () => {
    const onDone = vi.fn();
    render(<NameStep signedIn={false} onDone={onDone} onSkip={() => undefined} />);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Jelle’s Orchard' } });
    expect(screen.getByLabelText('Address on your network')).toHaveValue('jelles-orchard');
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(onDone).toHaveBeenCalled();
    expect(api.saveIdentity).not.toHaveBeenCalled();
    expect(useWizardStore.getState().draft).toMatchObject({ prettyName: 'Jelle’s Orchard', hostname: 'jelles-orchard' });
    expect(sessionStorage.getItem('yard-setup-draft')).toContain('jelles-orchard');
  });

  it('refuses a name the host would refuse', () => {
    const onDone = vi.fn();
    render(<NameStep signedIn={false} onDone={onDone} onSkip={() => undefined} />);
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Orchard' } });
    fireEvent.change(screen.getByLabelText('Address on your network'), { target: { value: 'bad name' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(onDone).not.toHaveBeenCalled();
    expect(screen.getByLabelText('Address on your network')).toHaveAccessibleDescription(/lowercase letters/);
  });

  it('skipping leaves a skipped draft for after sign-in', () => {
    const onSkip = vi.fn();
    render(<NameStep signedIn={false} onDone={() => undefined} onSkip={onSkip} />);
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    expect(onSkip).toHaveBeenCalled();
    expect(useWizardStore.getState().draft).toEqual({ skipped: true });
  });
});

describe('NameStep after sign-in', () => {
  it('starts from what the host has and saves through the API', async () => {
    api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'Europe/Amsterdam', timezones: ['Europe/Amsterdam', 'UTC'] });
    api.saveIdentity.mockResolvedValue({ identity: {} });
    const onDone = vi.fn();
    render(<NameStep signedIn onDone={onDone} onSkip={() => undefined} />);
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Orchard'));
    fireEvent.change(screen.getByLabelText('Time zone'), { target: { value: 'UTC' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(api.saveIdentity).toHaveBeenCalledWith({ prettyName: 'Orchard', hostname: 'orchard', timezone: 'UTC' });
    expect(api.patchWizard).toHaveBeenCalledWith({ steps: { name: 'done' } });
  });

  it('shows the host warning and stays', async () => {
    api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'UTC', timezones: ['UTC'] });
    api.saveIdentity.mockResolvedValue({ identity: {}, warning: 'saved, but pear.local and the proxy were not updated' });
    const onDone = vi.fn();
    render(<NameStep signedIn onDone={onDone} onSkip={() => undefined} />);
    await waitFor(() => expect(screen.getByLabelText('Name')).toHaveValue('Orchard'));
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(await screen.findByText(/pear.local and the proxy were not updated/)).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();
  });
});

const disk = (extra: Partial<SetupDisk> = {}): SetupDisk => ({ id: 'sdb', name: 'sdb', model: 'Seagate', sizeBytes: 4e12, hasData: false, fs: '', mountPoint: '', system: false, use: [], suggestedUse: [], freeBytes: 4e12, ...extra, ...(extra.name ? {} : { name: `4 TB ${extra.model ?? 'Seagate'}` }) });
const client = (disks: SetupDisk[] | null): DisksClient & { apply: ReturnType<typeof vi.fn>; setUse: ReturnType<typeof vi.fn> } => ({
  list: vi.fn().mockResolvedValue(disks),
  apply: vi.fn().mockResolvedValue(undefined),
  setUse: vi.fn().mockResolvedValue(undefined),
});

describe('DisksStep', () => {
  it('points to Storage and stays skippable when the server has no disks API', async () => {
    setDisksClient(client(null));
    const onSkip = vi.fn();
    render(<DisksStep onDone={() => undefined} onSkip={onSkip} />);
    expect(await screen.findByTestId('disks-unavailable')).toHaveTextContent('Disks are set up on the Storage page.');
    expect(screen.getByRole('link', { name: 'Open Storage' })).toHaveAttribute('href', '/storage');
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    expect(onSkip).toHaveBeenCalled();
  });

  it('formats an empty disk and sets it as the data disk, sending nothing before Continue', async () => {
    const c = client([disk(), disk({ id: 'sda', model: 'Samsung', system: true })]);
    setDisksClient(c);
    const onDone = vi.fn();
    render(<DisksStep onDone={onDone} onSkip={() => undefined} />);
    await screen.findByText('4 TB Seagate');
    expect(c.apply).not.toHaveBeenCalled();
    // An empty disk is never preselected for erasing: it needs a choice and the typed word.
    expect(screen.getByLabelText('What to do')).toHaveValue('ignore');
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'format' } });
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled();
    expect(screen.getByText('Advanced')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Type erase to confirm'), { target: { value: 'erase' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(c.apply).toHaveBeenCalledTimes(1);
    expect(c.apply).toHaveBeenCalledWith('sdb', 'format', { fs: 'ext4', use: ['apps', 'files'] });
    expect(useWizardStore.getState().filesDisk).toBe('sdb');
  });

  it('keeps a disk with files by default and needs "erase" typed to format it', async () => {
    const c = client([disk({ hasData: true, fs: 'ext4' })]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText('4 TB Seagate');
    expect(screen.getByLabelText('What to do')).toHaveValue('keep');
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'format' } });
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Type erase to confirm'), { target: { value: 'erase' } });
    expect(screen.getByRole('button', { name: 'Continue' })).toBeEnabled();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(c.apply).toHaveBeenCalledWith('sdb', 'format', { fs: 'ext4', confirm: 'erase', use: ['apps', 'files'] }));
  });

  it('leaves a disk alone when asked', async () => {
    const c = client([disk()]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText('4 TB Seagate');
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'ignore' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(api.patchWizard).toHaveBeenCalled());
    expect(c.apply).not.toHaveBeenCalled();
    expect(useWizardStore.getState().filesDisk).toBeNull();
  });
});

describe('DisksStep, what each disk is for', () => {
  const sys = (extra: Partial<SetupDisk> = {}) => disk({ id: 'sda', model: 'Samsung', system: true, use: ['apps'], suggestedUse: ['apps'], freeBytes: 3e11, ...extra });

  it('starts each disk at its suggested use and sends it with the setup', async () => {
    const c = client([sys(), disk({ id: 'sdb', suggestedUse: ['files'], hasData: true, fs: 'ext4' })]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText('4 TB Seagate');
    const files = within(screen.getByRole('group', { name: 'What 4 TB Seagate is for' }));
    expect(files.getByRole('button', { name: 'Files' })).toHaveAttribute('aria-pressed', 'true');
    expect(files.getByRole('button', { name: 'App data' })).toHaveAttribute('aria-pressed', 'false');
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(c.apply).toHaveBeenCalledWith('sdb', 'keep', { use: ['files'] }));
    expect(useWizardStore.getState().filesDisk).toBe('sdb');
    expect(c.setUse).not.toHaveBeenCalled();
  });

  it('keeps Apps on for the system disk, and sets its use after the setup when it changed', async () => {
    const c = client([sys(), disk({ id: 'sdb', suggestedUse: ['files'] })]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText('4 TB Seagate');
    const system = within(screen.getByRole('group', { name: 'What 4 TB Samsung is for' }));
    expect(system.getByRole('button', { name: 'App data' })).toBeDisabled();
    // The other disk takes the files, and the person wants them here too.
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'format' } });
    fireEvent.change(screen.getByLabelText('Type erase to confirm'), { target: { value: 'erase' } });
    fireEvent.click(system.getByRole('button', { name: 'Files' }));
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(c.setUse).toHaveBeenCalledWith('sda', ['apps', 'files']));
  });

  it('gives the system disk Files too while no other disk takes them', async () => {
    const c = client([sys(), disk({ id: 'sdb', suggestedUse: ['files'] })]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText('4 TB Seagate');
    const files = () => within(screen.getByRole('group', { name: 'What 4 TB Samsung is for' })).getByRole('button', { name: 'Files' });
    expect(files()).toHaveAttribute('aria-pressed', 'true');
    // The other disk takes the files: back to Yard's suggestion.
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'format' } });
    expect(files()).toHaveAttribute('aria-pressed', 'false');
    fireEvent.change(screen.getByLabelText('What to do'), { target: { value: 'ignore' } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(c.setUse).toHaveBeenCalledWith('sda', ['apps', 'files']));
  });

  it('picks the Files disk with the most free space for the apps files, and offers a choice only among several', async () => {
    const c = client([disk({ id: 'small', model: 'Small', freeBytes: 1e12, suggestedUse: ['files'] }), disk({ id: 'big', model: 'Big', freeBytes: 8e12, suggestedUse: ['files'] }), disk({ id: 'fast', model: 'Fast', freeBytes: 9e12, suggestedUse: ['apps'] })]);
    setDisksClient(c);
    render(<DisksStep onDone={() => undefined} onSkip={() => undefined} />);
    await screen.findByText('4 TB Big');
    for (const select of screen.getAllByLabelText('What to do')) fireEvent.change(select, { target: { value: 'format' } });
    for (const box of screen.getAllByLabelText('Type erase to confirm')) fireEvent.change(box, { target: { value: 'erase' } });
    const group = within(screen.getByRole('group', { name: 'Keep app files on' }));
    expect(group.getAllByRole('button').map((b) => b.textContent)).toEqual(['4 TB Big', '4 TB Small']);
    expect(group.getByRole('button', { name: /Big/ })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    await waitFor(() => expect(useWizardStore.getState().filesDisk).toBe('big'));
  });
});

describe('BackupsStep', () => {
  it('points to the Backups page when the server has no key to show, and can be skipped', async () => {
    setBackupsClient({ recoveryKey: () => Promise.resolve(null), confirmRecoveryKey: () => Promise.resolve() });
    const onSkip = vi.fn();
    render(<BackupsStep onDone={() => undefined} onSkip={onSkip} />);
    expect(await screen.findByTestId('backups-later')).toHaveTextContent('There is no recovery key to show yet.');
    fireEvent.click(screen.getByRole('button', { name: 'Skip for now' }));
    expect(onSkip).toHaveBeenCalled();
  });

  it('shows the recovery key and records that it was saved', async () => {
    const confirmRecoveryKey = vi.fn(() => Promise.resolve());
    setBackupsClient({
      recoveryKey: () => Promise.resolve({ key: 'ABCD-EFGH', confirmedAt: null, cloudDestinations: 0, warning: 'Keep it away from this server.' }),
      confirmRecoveryKey,
    });
    const onDone = vi.fn();
    render(<BackupsStep onDone={onDone} onSkip={() => undefined} />);
    expect(await screen.findByTestId('recovery-key')).toHaveTextContent('ABCD-EFGH');
    expect(screen.getByText('Keep it away from this server.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'I saved it' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(confirmRecoveryKey).toHaveBeenCalled();
  });
});
