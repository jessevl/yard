/**
 * @file settingsPane.test.tsx
 * @description Host is Yard's settings, so its pane is Frameer's settings kit's: the pages under Server, Yard and Tools with the open one current, the updates waiting beside Updates, and a search that finds a setting by its row's words or extra words and leads to its page. The model lists every Host page once, in the section's order, and every search entry belongs to a listed page.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { RouterProvider, createMemoryHistory } from '@tanstack/react-router';
import { describe, expect, it, vi } from 'vitest';
import { createAppRouter } from '@/router';
import { useAuthStore } from '@/stores/authStore';
import { getSection, PAGES } from './sections';
import { HOST_GROUPS, HOST_PAGE_ORDER, HOST_SETTING_ENTRIES, hostHref } from './settingsPages';

const never = () => new Promise<never>(() => undefined);
const api = vi.hoisted(() => ({
  isAuthenticated: vi.fn(() => true),
  getSetupStatus: vi.fn(() => Promise.resolve({ needed: false })),
  getMe: vi.fn(() => Promise.resolve({ id: 'u1', linuxName: 'jelle', role: 'admin' })),
  getHealth: vi.fn(() => Promise.resolve({ status: 'ok', version: 'test' })),
  getWizard: vi.fn(() => Promise.resolve({ finished: true, steps: { name: 'done', disks: 'done', reach: 'done', backups: 'skipped', app: 'skipped' } })),
  getHostUpdates: vi.fn(),
  getHostSystem: vi.fn(),
  getAttention: vi.fn(() => Promise.resolve([])),
  listAlerts: vi.fn(() => Promise.resolve([])),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

describe('the Host settings model', () => {
  it('lists every Host page once, in the section’s order, with its own address', () => {
    expect(HOST_PAGE_ORDER).toEqual(getSection('host').pages);
    expect(HOST_GROUPS.map((g) => g.title)).toEqual(['Server', 'Yard', 'Tools']);
    for (const id of HOST_PAGE_ORDER) expect(hostHref(id)).toBe(PAGES[id].to);
  });

  it('finds every search entry on a listed page', () => {
    const listed = new Set<string>(HOST_PAGE_ORDER);
    for (const entry of HOST_SETTING_ENTRIES) expect(listed.has(entry.section)).toBe(true);
  });
});

describe('the Host pane', () => {
  it('groups the pages with the open one current, counts the updates waiting, and searches', async () => {
    api.getHostUpdates.mockResolvedValue({ counts: { total: 3, security: 1, regular: 2 } });
    api.getHostSystem.mockImplementation(never);
    useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
    render(<RouterProvider router={createAppRouter(createMemoryHistory({ initialEntries: ['/host/time'] }))} />);
    const pane = await screen.findByTestId('pane', {}, { timeout: 10_000 });
    const nav = within(pane).getByRole('navigation', { name: 'Settings' });
    expect(within(nav).getAllByRole('heading', { level: 3 }).map((h) => h.textContent)).toEqual(['Server', 'Yard', 'Tools']);
    expect(within(nav).getByRole('link', { name: 'Time and language' })).toHaveAttribute('aria-current', 'page');
    await waitFor(() => expect(within(nav).getByRole('link', { name: /^Updates/ })).toHaveTextContent('3'));
    expect(within(nav).getByText(', 3 updates waiting')).toBeInTheDocument();

    fireEvent.change(within(pane).getByRole('searchbox', { name: 'Search settings' }), { target: { value: 'ntp' } });
    const found = within(pane).getByRole('link', { name: 'Set the clock from the internet · Time and language' });
    expect(found).toHaveAttribute('href', '/host/time');
    fireEvent.change(within(pane).getByRole('searchbox', { name: 'Search settings' }), { target: { value: 'quiet hours' } });
    expect(within(pane).getByRole('link', { name: 'Quiet time · Notifications' })).toHaveAttribute('href', '/host/notifications');
  }, 20_000);
});
