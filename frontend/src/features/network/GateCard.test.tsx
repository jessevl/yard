/**
 * @file GateCard.test.tsx
 * @description The "Sign in from the internet" card: off by default, needs a name before it can be turned on, sends the name and the switch, shows the server's refusal as it came, and lists what the name answers.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useNetworkStore } from '@/stores/networkStore';
import { GateCard } from './GateCard';

const OFF: api.GateSettings = { enabled: false, host: '', url: '', paths: ['GET /', 'POST /api/yard/auth/login'], publicRoutes: [] };

beforeEach(() => {
  vi.restoreAllMocks();
  useNetworkStore.setState({ gate: OFF });
  useAuthStore.setState({ me: { id: 'u1', owner: true } as never });
  vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [], gate: OFF });
  vi.spyOn(api, 'getNetworkStatus').mockRejectedValue(new Error('no status'));
});

describe('GateCard', () => {
  it('is off, and cannot be turned on without a name', () => {
    render(<GateCard />);
    expect(screen.getByRole('switch', { name: 'Sign in from the internet' })).not.toBeChecked();
    expect(screen.getByRole('switch', { name: 'Sign in from the internet' })).toBeDisabled();
  });

  it('turns on with the name that was typed', async () => {
    const on = { ...OFF, enabled: true, host: 'signin.example.net', url: 'https://signin.example.net' };
    const save = vi.spyOn(api, 'saveGate').mockResolvedValue({ gate: on });
    vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [], gate: on });
    render(<GateCard />);
    fireEvent.change(screen.getByLabelText('Sign-in name'), { target: { value: ' Signin.Example.net ' } });
    fireEvent.click(screen.getByRole('switch', { name: 'Sign in from the internet' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith({ enabled: true, host: 'signin.example.net' }));
    expect(useNetworkStore.getState().gate?.enabled).toBe(true);
  });

  it('shows the refusal as the server said it', async () => {
    vi.spyOn(api, 'saveGate').mockRejectedValue(new ClientResponseError({ status: 400, response: { message: '"signin" must be a name on your own domain, like signin.example.net' } }));
    render(<GateCard />);
    fireEvent.change(screen.getByLabelText('Sign-in name'), { target: { value: 'signin' } });
    fireEvent.click(screen.getByRole('switch', { name: 'Sign in from the internet' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('must be a name on your own domain');
  });

  it('asks before turning off while public routes depend on it, and says which', async () => {
    const on = { ...OFF, enabled: true, host: 'signin.example.net', url: 'https://signin.example.net', publicRoutes: ['docs.example.net', 'mail.example.net'] };
    useNetworkStore.setState({ gate: on });
    const save = vi.spyOn(api, 'saveGate').mockResolvedValue({ gate: { ...on, enabled: false, url: '' } });
    vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [], gate: { ...on, enabled: false, url: '' } });
    render(<GateCard />);
    fireEvent.click(screen.getByRole('switch', { name: 'Sign in from the internet' }));
    expect(save).not.toHaveBeenCalled();
    expect(await screen.findByTestId('gate-dependents')).toHaveTextContent('docs.example.net');
    expect(screen.getByTestId('gate-dependents')).toHaveTextContent('mail.example.net');
    fireEvent.click(screen.getByRole('button', { name: 'Turn it off' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith({ enabled: false, host: 'signin.example.net' }));
  });

  it('turns off at once when no public route depends on it', async () => {
    const on = { ...OFF, enabled: true, host: 'signin.example.net', url: 'https://signin.example.net' };
    useNetworkStore.setState({ gate: on });
    const save = vi.spyOn(api, 'saveGate').mockResolvedValue({ gate: { ...on, enabled: false, url: '' } });
    vi.spyOn(api, 'listRoutes').mockResolvedValue({ yardHost: 'orchard.local', routes: [], gate: { ...on, enabled: false, url: '' } });
    render(<GateCard />);
    fireEvent.click(screen.getByRole('switch', { name: 'Sign in from the internet' }));
    await waitFor(() => expect(save).toHaveBeenCalled());
  });

  it('lists what the name answers', () => {
    render(<GateCard />);
    expect(screen.getByTestId('gate-paths')).toHaveTextContent('POST /api/yard/auth/login');
  });

  it('is read-only for an admin who is not the owner', () => {
    useAuthStore.setState({ me: { id: 'u2', owner: false } as never });
    render(<GateCard />);
    expect(screen.getByRole('switch', { name: /sign in from the internet/i })).toBeDisabled();
    expect(screen.getByLabelText('Sign-in name')).toBeDisabled();
    expect(screen.getByText('Only the owner can change this.')).toBeVisible();
  });
});
