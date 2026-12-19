/**
 * @file DatabaseAdminSection.test.tsx
 * @description The database admin switch: hidden for an app without one, off by default with no link, sends the change and waits for the job, shows the link once on, and says why when the job fails.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, AppRoute } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useDbAdminStore } from '@/stores/dbAdminStore';
import { useUpdatesStore } from '@/stores/updatesStore';
import { DatabaseAdminSection } from './DatabaseAdminSection';

const api = vi.hoisted(() => ({ listSuite: vi.fn(), setSuiteDbAdmin: vi.fn(), getJob: vi.fn(), makeDbAdminLogin: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));

const app = (slug: string) => ({ slug, name: slug === 'harbour' ? 'Harbour' : 'Lighthouse', webPort: 8070, containers: [] }) as unknown as App;
const suite = (id: string, available: boolean, on: boolean, managed = false) => ({ id, dbAdminAvailable: available, dbAdmin: on, managed });
const job = (status: string, error = '') => ({ id: 'j1', status, error });

beforeEach(() => {
  vi.clearAllMocks();
  useDbAdminStore.setState({ apps: {}, logins: {}, busy: null, errors: {} });
  useAuthStore.setState({ me: { id: 'u1', owner: true } as never });
  useUpdatesStore.setState({ routes: { harbour: [{ id: 'r1', host: 'mail.orchard.local', home: true } as AppRoute] } });
});

describe('DatabaseAdminSection', () => {
  it('is not shown for an app without the switch', async () => {
    api.listSuite.mockResolvedValue([suite('lighthouse', false, false)]);
    render(<DatabaseAdminSection app={app('lighthouse')} />);
    await waitFor(() => expect(api.listSuite).toHaveBeenCalled());
    expect(screen.queryByRole('switch')).toBeNull();
  });

  it('is off by default and shows the address as text, not a link', async () => {
    api.listSuite.mockResolvedValue([suite('harbour', true, false)]);
    render(<DatabaseAdminSection app={app('harbour')} />);
    const toggle = await screen.findByRole('switch', { name: 'Database admin for Harbour' });
    expect(toggle).toHaveAttribute('aria-checked', 'false');
    expect(screen.getByText(/https:\/\/mail\.orchard\.local\/_\//)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'https://mail.orchard.local/_/' })).toBeNull();
    expect(screen.getByText(/sign in with the owner/)).toHaveTextContent('Home network and Tailscale only.');
  });

  it('turns it on through the job and then shows the link', async () => {
    api.listSuite.mockResolvedValueOnce([suite('harbour', true, false)]).mockResolvedValue([suite('harbour', true, true)]);
    api.setSuiteDbAdmin.mockResolvedValue('j1');
    api.getJob.mockResolvedValue(job('succeeded'));
    render(<DatabaseAdminSection app={app('harbour')} />);
    fireEvent.click(await screen.findByRole('switch', { name: 'Database admin for Harbour' }));
    await waitFor(() => expect(api.setSuiteDbAdmin).toHaveBeenCalledWith('harbour', true));
    expect(await screen.findByRole('link', { name: 'https://mail.orchard.local/_/' })).toHaveAttribute('href', 'https://mail.orchard.local/_/');
    expect(screen.getByRole('switch', { name: 'Database admin for Harbour' })).toHaveAttribute('aria-checked', 'true');
  });

  it('turns it off and hides the link again', async () => {
    api.listSuite.mockResolvedValueOnce([suite('harbour', true, true)]).mockResolvedValue([suite('harbour', true, false)]);
    api.setSuiteDbAdmin.mockResolvedValue('j1');
    api.getJob.mockResolvedValue(job('succeeded'));
    render(<DatabaseAdminSection app={app('harbour')} />);
    expect(await screen.findByRole('link', { name: 'https://mail.orchard.local/_/' })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('switch', { name: 'Database admin for Harbour' }));
    await waitFor(() => expect(api.setSuiteDbAdmin).toHaveBeenCalledWith('harbour', false));
    await waitFor(() => expect(screen.queryByRole('link', { name: 'https://mail.orchard.local/_/' })).toBeNull());
  });

  it('shows why a failed job failed and keeps the switch where it was', async () => {
    api.listSuite.mockResolvedValue([suite('harbour', true, false)]);
    api.setSuiteDbAdmin.mockResolvedValue('j1');
    api.getJob.mockResolvedValue(job('failed', 'compose up failed: boom'));
    render(<DatabaseAdminSection app={app('harbour')} />);
    fireEvent.click(await screen.findByRole('switch', { name: 'Database admin for Harbour' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('compose up failed: boom');
    expect(screen.getByRole('switch', { name: 'Database admin for Harbour' })).toHaveAttribute('aria-checked', 'false');
  });

  it('is not shown to an admin who is not the owner', async () => {
    useAuthStore.setState({ me: { id: 'u2', owner: false } as never });
    api.listSuite.mockResolvedValue([suite('harbour', true, false, true)]);
    render(<DatabaseAdminSection app={app('harbour')} />);
    await waitFor(() => expect(api.listSuite).toHaveBeenCalled());
    expect(screen.queryByRole('switch')).toBeNull();
  });

  it('under Yard, switching on shows the e-mail and the password once, with copy buttons', async () => {
    api.listSuite.mockResolvedValueOnce([suite('harbour', true, false, true)]).mockResolvedValue([suite('harbour', true, true, true)]);
    api.setSuiteDbAdmin.mockResolvedValue('j1');
    api.getJob.mockResolvedValue(job('succeeded'));
    api.makeDbAdminLogin.mockResolvedValue({ email: 'dbadmin@harbour.yard.local', password: 'S3cret-Pass-Word-123456' });
    const write = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText: write } });
    render(<DatabaseAdminSection app={app('harbour')} />);
    expect(screen.queryByText('dbadmin@harbour.yard.local')).toBeNull();
    fireEvent.click(await screen.findByRole('switch', { name: 'Database admin for Harbour' }));
    expect(await screen.findByText('dbadmin@harbour.yard.local')).toBeInTheDocument();
    expect(screen.getByText('S3cret-Pass-Word-123456')).toBeInTheDocument();
    expect(screen.getByText(/Shown once/)).toHaveTextContent('home or on Tailscale');
    fireEvent.click(screen.getByRole('button', { name: 'Copy password' }));
    await waitFor(() => expect(write).toHaveBeenCalledWith('S3cret-Pass-Word-123456'));
    expect(useDbAdminStore.getState().logins.harbour).toBeDefined();
    // Switching off forgets it.
    api.listSuite.mockResolvedValue([suite('harbour', true, false, true)]);
    fireEvent.click(screen.getByRole('switch', { name: 'Database admin for Harbour' }));
    await waitFor(() => expect(api.setSuiteDbAdmin).toHaveBeenCalledWith('harbour', false));
    await waitFor(() => expect(screen.queryByText('S3cret-Pass-Word-123456')).toBeNull());
  });

  it('under Yard, an app that is already on offers a new password instead of showing the old one', async () => {
    api.listSuite.mockResolvedValue([suite('harbour', true, true, true)]);
    api.makeDbAdminLogin.mockResolvedValue({ email: 'dbadmin@harbour.yard.local', password: 'Another-Pass-123456789' });
    render(<DatabaseAdminSection app={app('harbour')} />);
    expect(screen.queryByText(/Shown once/)).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: 'New password' }));
    expect(await screen.findByText('Another-Pass-123456789')).toBeInTheDocument();
  });
});
