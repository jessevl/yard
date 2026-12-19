/**
 * @file RootLayout.test.tsx
 * @description The start screen: a status region with the stacking containers' box above "Starting Yard…".
 */
import { fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { RootLayout } from './RootLayout';

const original = useAuthStore.getState();

afterEach(() => useAuthStore.setState(original, true));

describe('RootLayout start screen', () => {
  it('shows the stacking picture above "Starting Yard…" in a status region', () => {
    useAuthStore.setState({ phase: 'starting', start: vi.fn(() => Promise.resolve()) });
    render(<RootLayout />);
    const status = screen.getByRole('status');
    expect(status).toHaveTextContent('Starting Yard…');
    const box = status.querySelector('[aria-hidden="true"]');
    expect(box).not.toBeNull();
    expect(box).toHaveClass('h-[120px]', 'w-[160px]');
  });
});

describe('RootLayout error screen', () => {
  it('shows the container off its bay above its words, with the retry', () => {
    useAuthStore.setState({ phase: 'error', errorMessage: 'No answer from Yard.', start: vi.fn(() => Promise.resolve()) });
    render(<RootLayout />);
    const heading = screen.getByRole('heading', { name: 'Yard could not start' });
    const picture = heading.parentElement?.querySelector('[aria-hidden="true"]');
    expect(picture).toHaveClass('h-[120px]', 'w-[168px]');
    expect(picture?.compareDocumentPosition(heading)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(screen.getByText('No answer from Yard.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
  });
});

describe('RootLayout member', () => {
  it('shows a member only Your account: no rail, no sections, no first-run wizard', async () => {
    vi.spyOn(api, 'getAccount').mockResolvedValue({ id: 'm1', name: 'Sam', signInName: 'sam', email: 'sam@example.com', role: 'member', owner: false, twoStep: false, login: 'none' });
    vi.spyOn(api, 'getMyShares').mockResolvedValue({ shares: [], username: 'sam', samba: 'none' });
    vi.spyOn(api, 'getSuiteSwitcher').mockResolvedValue({ apps: [] });
    const wizard = vi.spyOn(api, 'getWizard');
    useAuthStore.setState({ phase: 'ready', me: { id: 'm1', linuxName: 'sam', name: 'Sam', email: 'sam@example.com', role: 'member', owner: false }, start: vi.fn(() => Promise.resolve()) });
    render(<RootLayout />);
    expect(await screen.findByRole('heading', { name: 'Your account' })).toBeInTheDocument();
    expect(screen.getByTestId('member-shell')).toBeInTheDocument();
    expect(screen.queryByRole('navigation', { name: /sections|main/i })).toBeNull();
    expect(screen.queryByText('People')).toBeNull();
    expect(wizard).not.toHaveBeenCalled();
    // The member has the same account button as the rail, with its menu.
    fireEvent.click(screen.getByRole('button', { name: 'Account (Sam)' }));
    const menu = await screen.findByRole('dialog', { name: 'Account' });
    expect(within(menu).getByText('sam@example.com')).toBeInTheDocument();
    expect(within(menu).getByRole('button', { name: /Sign out/ })).toBeInTheDocument();
  });
});
