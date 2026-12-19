/**
 * @file RootLayout.gate.test.tsx
 * @description The root layout on the public sign-in name: a signed-in admin sees only the sign-in panel (no shell, no first-run wizard), and a member is handed to the app through the plain forward-auth screen.
 */
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { RootLayout } from './RootLayout';

describe('RootLayout on the public sign-in name', () => {
  afterEach(() => {
    cleanup();
    useAuthStore.setState({ gate: false });
  });

  it('shows a signed-in admin only the sign-in panel: no shell, no wizard', () => {
    const wizard = vi.spyOn(api, 'getWizard');
    useAuthStore.setState({ phase: 'ready', gate: true, me: { id: 'a1', linuxName: 'jelle', name: 'Jelle', email: 'j@example.com', role: 'admin', owner: true }, start: vi.fn(() => Promise.resolve()) });
    render(<RootLayout />);
    expect(screen.getByTestId('gate-panel')).toBeInTheDocument();
    expect(screen.queryByRole('navigation')).toBeNull();
    expect(wizard).not.toHaveBeenCalled();
  });

  it('hands a member to the app through the forward-auth page, in the plain screen', async () => {
    const grant = vi.spyOn(api, 'grantForwardAuth').mockResolvedValue('https://mail.example.net/.yard/auth/callback?code=x&rd=%2F');
    window.history.pushState({}, '', '/forward-auth?rd=' + encodeURIComponent('https://mail.example.net/'));
    useAuthStore.setState({ phase: 'ready', gate: true, me: { id: 'm1', linuxName: 'sam', name: 'Sam', email: 'sam@example.com', role: 'member', owner: false }, start: vi.fn(() => Promise.resolve()) });
    render(<RootLayout />);
    await waitFor(() => expect(grant).toHaveBeenCalledWith('https://mail.example.net/'));
    expect(screen.getByTestId('forward-auth-page')).toBeInTheDocument();
    expect(screen.queryByTestId('member-shell')).toBeNull();
    window.history.pushState({}, '', '/');
  });
});
