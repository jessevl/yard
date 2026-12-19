/**
 * @file AppShell.paneheading.test.tsx
 * @description The pane's heading on desktop: the section's name is AppFrame's heading row at the top of the pane (in line with the docked bar), not part of the pane's content, docked and floating. While the pane docks the bar's breadcrumb starts below the section (empty on a section's landing, where the stage keeps a name); while it floats or is collapsed the breadcrumb starts with the section again. On a phone the drawer's title names the section.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { RouterProvider, createMemoryHistory } from '@tanstack/react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createAppRouter } from '@/router';
import { useAuthStore } from '@/stores/authStore';
import { useUIStore } from '@/stores/uiStore';

const api = vi.hoisted(() => ({
  isAuthenticated: vi.fn(() => true),
  getSetupStatus: vi.fn(() => Promise.resolve({ needed: false })),
  getMe: vi.fn(() => Promise.resolve({ id: 'u1', linuxName: 'jelle', role: 'admin' })),
  getHealth: vi.fn(() => Promise.resolve({ status: 'ok', version: 'test' })),
  getWizard: vi.fn(() => Promise.resolve({ finished: true, steps: { name: 'done', disks: 'done', reach: 'done', backups: 'skipped', app: 'skipped' } })),
  getHostSummary: vi.fn(() => new Promise(() => undefined)),
  getHostCurrent: vi.fn(() => new Promise(() => undefined)),
  getHostHistory: vi.fn(() => new Promise(() => undefined)),
  getStorageSummary: vi.fn(() => new Promise(() => undefined)),
  listApps: vi.fn(() => new Promise(() => undefined)),
  getAttention: vi.fn(() => Promise.resolve([])),
  listAlerts: vi.fn(() => Promise.resolve([])),
  listActivity: vi.fn(() => Promise.resolve({ items: [], next: '' })),
  getDockerDF: vi.fn(() => new Promise(() => undefined)),
  getDockerPage: vi.fn(() => new Promise(() => undefined)),
  getHostUpdates: vi.fn(() => new Promise(() => undefined)),
  subscribeTopic: vi.fn(() => () => undefined),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function renderShell(path: string) {
  useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
  return render(<RouterProvider router={createAppRouter(createMemoryHistory({ initialEntries: [path] }))} />);
}

function crumbNames(): string[] {
  const nav = screen.getByRole('navigation', { name: 'Breadcrumb' });
  return within(nav)
    .queryAllByRole('listitem')
    .map((item) => item.textContent ?? '');
}

afterEach(() => {
  globalThis.__media = () => false;
  useUIStore.setState({ paneCollapsed: false, compactPaneOpen: false, drawerOpen: false });
});

describe('the pane heading', () => {
  it('names the section in the pane head row while the pane docks, and the breadcrumb starts below it', async () => {
    renderShell('/alerts');
    const pane = await screen.findByRole('complementary', { name: 'Overview' });
    const head = pane.querySelector('[data-frame-pane-head]') as HTMLElement;
    expect(head).toBeTruthy();
    expect(within(head).getByRole('heading', { level: 2, name: 'Overview' })).toBeInTheDocument();
    // The pane's content draws no heading of its own: the name is said once.
    expect(within(screen.getByTestId('pane')).queryByRole('heading', { level: 2 })).toBeNull();
    await waitFor(() => expect(document.getElementById('stage-title')).toHaveTextContent('Alerts'));
    expect(crumbNames()).toEqual(['Alerts']);
  }, 20_000);

  it('leaves the docked breadcrumb empty on a section’s landing, and the stage keeps its name', async () => {
    renderShell('/');
    await screen.findByRole('complementary', { name: 'Overview' });
    expect(crumbNames()).toEqual([]);
    expect(screen.getByRole('main', { name: 'Overview' })).toBeInTheDocument();
  }, 20_000);

  it('keeps the section as the first crumb while the pane is collapsed', async () => {
    useUIStore.setState({ paneCollapsed: true });
    renderShell('/alerts');
    await waitFor(() => expect(document.getElementById('stage-title')).toHaveTextContent('Alerts'));
    expect(screen.queryByRole('complementary', { name: 'Overview' })).toBeNull();
    expect(crumbNames()).toEqual(['Overview', 'Alerts']);
  }, 20_000);

  it('keeps the section as the first crumb in a compact window, and the floating pane has the heading row', async () => {
    globalThis.__media = (q) => q.includes('min-width: 768px');
    renderShell('/alerts');
    await waitFor(() => expect(document.getElementById('stage-title')).toHaveTextContent('Alerts'));
    expect(crumbNames()).toEqual(['Overview', 'Alerts']);
    fireEvent.keyDown(window, { key: '\\', ctrlKey: true });
    const pane = await screen.findByTestId('pane');
    // The frame's column: the heading row, then the box that holds the pane's content.
    const head = pane.parentElement?.parentElement?.querySelector(':scope > [data-frame-pane-head]') as HTMLElement;
    expect(head).toBeTruthy();
    // The floating pane is hidden from the accessibility tree until it has slid in.
    await waitFor(() => expect(within(head).getByRole('heading', { level: 2, name: 'Overview' })).toBeInTheDocument());
    expect(within(pane).queryByRole('heading', { level: 2 })).toBeNull();
    expect(crumbNames()).toEqual(['Overview', 'Alerts']);
  }, 20_000);

  it('leaves the title to the drawer on a phone', async () => {
    globalThis.__media = (q) => q.includes('max-width') && !q.includes('min-width');
    useUIStore.setState({ drawerOpen: true });
    renderShell('/alerts');
    const pane = await screen.findByTestId('pane');
    expect(document.querySelector('[data-frame-pane-head]')).toBeNull();
    expect(within(pane).queryByRole('heading', { level: 2 })).toBeNull();
    expect(screen.getByRole('dialog', { name: 'Overview' })).toBeInTheDocument();
  }, 20_000);
});
