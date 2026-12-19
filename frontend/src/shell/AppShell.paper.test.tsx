/**
 * @file AppShell.paper.test.tsx
 * @description On desktop the rail stands on the canvas and the paper is on AppFrame's one card, which holds the docked pane (an aside named for the section) and then the stage; on a phone it is on the stage. The stylesheet hides the grain in print and forced colours.
 */
import { render, screen } from '@testing-library/react';
import { RouterProvider, createMemoryHistory } from '@tanstack/react-router';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createAppRouter } from '@/router';
import { useAuthStore } from '@/stores/authStore';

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

function renderShell() {
  useAuthStore.setState({ phase: 'starting', me: null, errorMessage: null });
  return render(<RouterProvider router={createAppRouter(createMemoryHistory({ initialEntries: ['/'] }))} />);
}

afterEach(() => {
  globalThis.__media = () => false;
});

describe('paper surfaces', () => {
  it('sit on the card that holds the pane and the stage on desktop, not on the rail', async () => {
    globalThis.__media = () => false;
    renderShell();
    const pane = await screen.findByRole('complementary', { name: 'Overview' });
    const frame = screen.getByTestId('app-frame');
    const rail = screen.getByTestId('rail');
    const card = frame.querySelector('[data-frame-card]') as HTMLElement;
    // The rail stands on the canvas, outside the card: no paper of its own.
    expect(frame).toContainElement(rail);
    expect(card).not.toContainElement(rail);
    expect(rail.closest('.paper-surface')).toBeNull();
    // The card is white (--paper), on purpose, not because .paper-surface happens to win.
    expect(card).toHaveClass('paper-surface', 'bg-[var(--paper)]');
    // The pane is the card's first column, then the stage.
    expect(card.firstElementChild).toBe(pane);
    expect(pane).toContainElement(screen.getByTestId('pane'));
    const main = screen.getByRole('main');
    expect(card).toContainElement(main);
    expect(pane.compareDocumentPosition(main) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  }, 20_000);

  it('sit on the stage on a phone', async () => {
    globalThis.__media = (q) => q.includes('max-width') && !q.includes('min-width');
    renderShell();
    await screen.findByRole('main');
    expect(document.getElementById('main')).toHaveClass('paper-surface');
  }, 20_000);

  it('lets the phone stage shrink to the screen so its content scrolls (min-h-0 guard)', async () => {
    globalThis.__media = (q) => q.includes('max-width') && !q.includes('min-width');
    renderShell();
    await screen.findByRole('main');
    // Without min-h-0 a flex child grows to its content inside the overflow-hidden root and nothing scrolls.
    expect(document.getElementById('main')).toHaveClass('min-h-0');
  }, 20_000);

  it('are hidden in print and forced colours', () => {
    const css = readFileSync(resolve(process.cwd(), 'frameer/src/styles/paper.css'), 'utf8');
    expect(css).toMatch(/@media print, \(forced-colors: active\)/);
  });
});
