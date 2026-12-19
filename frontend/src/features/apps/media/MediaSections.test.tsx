/**
 * @file MediaSections.test.tsx
 * @description A media app's panel: "Sign-in" with the password reset (one typed password, the call, the job), the key revealed on request with Copy and hidden again, and a new key after a confirmation.
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useJobsStore } from '@/stores/jobsStore';
import { useMediaStore } from '@/stores/mediaStore';
import { job } from './mediaFixtures';
import { MediaSections } from './MediaSections';

const api = vi.hoisted(() => ({
  getMediaApp: vi.fn(),
  matchMediaFolders: vi.fn(),
  resetMediaPassword: vi.fn(),
  revealMediaKey: vi.fn(),
  rotateMediaKey: vi.fn(),
  getJob: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
  followJobLog: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const folders = { uses: [{ app: 'sabnzbd', name: 'SABnzbd', path: '/mnt/data/media-stack', disk: 'data' }], problem: '' };
const app = { user: 'jelle', apiKey: '••••3f9a', folders };

beforeEach(() => {
  vi.clearAllMocks();
  vi.useRealTimers();
  useMediaStore.getState().reset();
  useJobsStore.setState({ jobs: {}, actions: {} });
  api.getMediaApp.mockResolvedValue(app);
  api.getJob.mockResolvedValue(job('j1', 'running'));
});
afterEach(() => vi.useRealTimers());

describe('Sign-in', () => {
  it('resets the password with one typed password and follows the job', async () => {
    api.resetMediaPassword.mockResolvedValue('j1');
    render(<MediaSections id="sabnzbd" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Reset password' }));
    const dialog = within(await screen.findByRole('dialog'));
    const go = dialog.getByRole('button', { name: 'Reset password' });
    expect(go).toBeDisabled();
    fireEvent.change(dialog.getByLabelText('New password'), { target: { value: 'short' } });
    expect(go).toBeDisabled();
    fireEvent.change(dialog.getByLabelText('New password'), { target: { value: 'a much longer one' } });
    expect(go).toBeEnabled();
    fireEvent.click(go);
    await waitFor(() => expect(api.resetMediaPassword).toHaveBeenCalledWith('sabnzbd', 'a much longer one'));
    expect(await dialog.findByText(/Setting the new password in SABnzbd/)).toBeInTheDocument();
    expect(dialog.queryByLabelText('New password')).toBeNull();
  });

  it('shows the key only on request, copies it and hides it again', async () => {
    api.revealMediaKey.mockResolvedValue('0123456789abcdef3f9a');
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    render(<MediaSections id="sabnzbd" />);
    expect(await screen.findByTestId('media-key-masked')).toHaveTextContent('••••3f9a');
    expect(screen.queryByTestId('media-key')).toBeNull();
    expect(api.revealMediaKey).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Show API key' }));
    expect(await screen.findByTestId('media-key')).toHaveTextContent('0123456789abcdef3f9a');
    fireEvent.click(screen.getByRole('button', { name: 'Copy API key' }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('0123456789abcdef3f9a'));
    expect(await screen.findByText('Copied')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Hide API key' }));
    expect(screen.queryByTestId('media-key')).toBeNull();
    expect(screen.getByTestId('media-key-masked')).toBeInTheDocument();
  });

  it('hides the key by itself after a while', async () => {
    api.revealMediaKey.mockResolvedValue('secretkey');
    vi.useFakeTimers({ shouldAdvanceTime: true });
    render(<MediaSections id="sabnzbd" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Show API key' }));
    await screen.findByTestId('media-key');
    act(() => {
      vi.advanceTimersByTime(31_000);
    });
    expect(screen.queryByTestId('media-key')).toBeNull();
  });

  it('makes a new key only after a confirmation, then follows the job', async () => {
    api.rotateMediaKey.mockResolvedValue('j1');
    render(<MediaSections id="sabnzbd" />);
    fireEvent.click(await screen.findByRole('button', { name: 'Make a new key' }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText(/The old key stops working/)).toBeInTheDocument();
    expect(api.rotateMediaKey).not.toHaveBeenCalled();
    fireEvent.click(dialog.getByRole('button', { name: 'Make a new key' }));
    await waitFor(() => expect(api.rotateMediaKey).toHaveBeenCalledWith('sabnzbd'));
    expect(await screen.findByText(/Making a new key/)).toBeInTheDocument();
  });
});

describe('Folders', () => {
  it('says the apps share one folder', async () => {
    render(<MediaSections id="sabnzbd" />);
    expect(await screen.findByText(/The apps share one folder/)).toBeInTheDocument();
    expect(screen.getByText('/mnt/data/media-stack')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Use one folder for both' })).toBeNull();
  });

  it('warns when the apps differ and offers one click to fix it, following the job', async () => {
    const problem = 'SABnzbd uses /mnt/a/media-stack on a; Reel uses /mnt/b/media-stack on b. They do not share one folder.';
    api.getMediaApp.mockResolvedValue({
      ...app,
      folders: { problem, uses: [{ app: 'sabnzbd', name: 'SABnzbd', path: '/mnt/a/media-stack', disk: 'a' }, { app: 'reel', name: 'Reel', path: '/mnt/b/media-stack', disk: 'b' }] },
    });
    api.matchMediaFolders.mockResolvedValue('j1');
    render(<MediaSections id="sabnzbd" />);
    expect(await screen.findByRole('alert')).toHaveTextContent(problem);
    fireEvent.click(screen.getByRole('button', { name: 'Use one folder for both' }));
    await waitFor(() => expect(api.matchMediaFolders).toHaveBeenCalled());
    expect(await screen.findByText(/Pointing the apps at one folder/)).toBeInTheDocument();
  });
});
