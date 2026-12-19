/**
 * @file OverviewPage.picture.test.tsx
 * @description The yard on Overview: an image with the generated label on a desktop and on a phone, the phone's fade into the paper, the attention strip after the picture in the page, and the reading state before the apps arrive.
 * Used by: the test run.
 */
import { act, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { alert, app, summary } from '@/pictures/yard/fixtures';
import { useActivityStore } from '@/stores/activityStore';
import { useAlertsStore } from '@/stores/alertsStore';
import { useAppsStore } from '@/stores/appsStore';
import { useBackupsStore } from '@/stores/backupsStore';
import { useHostStore } from '@/stores/hostStore';
import { useHostUpdatesStore } from '@/stores/hostUpdatesStore';
import { useNetworkStore } from '@/stores/networkStore';
import { useDisksStore } from '@/stores/disksStore';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useTailscaleStore } from '@/stores/tailscaleStore';
import { OverviewPage } from './OverviewPage';

vi.mock('@/lib/useTopic', () => ({ useTopic: () => undefined }));
vi.mock('@/lib/useAppTopics', () => ({ useAppTopics: () => undefined }));
vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, ...rest }: { href: string; children?: ReactNode }) => <a href={href} {...rest}>{children}</a> }));

const none = () => Promise.resolve();

function seed(apps: ReturnType<typeof app>[] | null) {
  useHostStore.setState({ load: none, summary: summary() });
  useAppsStore.setState({
    loadList: none,
    list: apps && { apps, system: [], counts: { all: apps.length, running: apps.length, attention: 0, stopped: 0, updates: 0, unmanaged: 0 }, totals: { containers: apps.length, cpuPercent: 0, memBytes: 0 } },
  });
  useAlertsStore.setState({ loadAttention: none, attention: apps ? [alert({ link: '/apps/paperless', title: 'Paperless keeps restarting' })] : [], attentionLoaded: Boolean(apps) });
  useActivityStore.setState({ load: none, loaded: Boolean(apps) });
  useNetworkStore.setState({ load: none, loaded: Boolean(apps) });
  useTailscaleStore.setState({ load: none });
  useHostUpdatesStore.setState({ load: none, data: apps ? ({ counts: { total: 0, security: 0, regular: 0 } } as never) : null });
  useDisksStore.setState({ load: none, list: apps ? ({ disks: [], summary: { used: 0, size: 0, disks: 0, new: 0 } } as never) : null });
  useStorageMapStore.setState({ load: none, map: apps ? ({ disks: [], parts: [], summary: { sentence: '' } } as never) : null });
  useBackupsStore.setState({ load: none, loadCoverage: none, overview: apps ? ({ jobs: [], destinations: [] } as never) : null, coverage: apps ? ({ items: [] } as never) : null });
}

async function show() {
  render(<OverviewPage />);
  await act(async () => {});
}

beforeEach(() => seed([app('immich', { containers: 3 }), app('paperless', { state: 'restarting' })]));
afterEach(() => {
  globalThis.__media = () => false;
});

describe('Overview picture', () => {
  it('is an image with the generated label on a desktop, after the attention strip', async () => {
    await show();
    const picture = screen.getByRole('img', { name: 'The yard: 2 apps. Paperless keeps restarting.' });
    expect(picture).toHaveClass('min-h-[200px]');
    const strip = screen.getAllByRole('link', { name: /Paperless keeps restarting/ })[0] as HTMLElement;
    expect(picture.compareDocumentPosition(strip) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
    expect(screen.queryByTestId('overview-picture-fade')).toBeNull();
  });

  it('is 150 px on a phone with a fade into the paper, and the strip follows it', async () => {
    globalThis.__media = (q) => q.includes('max-width') && !q.includes('min-width');
    await show();
    const picture = screen.getByRole('img', { name: /^The yard: 2 apps/ });
    expect(picture).toHaveClass('h-[150px]');
    const fade = screen.getByTestId('overview-picture-fade');
    expect(fade).toHaveAttribute('aria-hidden', 'true');
    expect(fade.getAttribute('style')).toContain('linear-gradient(180deg, transparent 45%, var(--paper) 92%)');
    const strip = screen.getAllByRole('link', { name: /Paperless keeps restarting/ })[0] as HTMLElement;
    expect(picture.compareDocumentPosition(strip) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(strip.closest('.z-\\[1\\]')).not.toBeNull();
  });

  it('holds the cards behind a skeleton of their size until the first reads arrive, so nothing shifts', async () => {
    seed(null);
    await show();
    expect(screen.getByRole('status', { name: 'Reading the server…' })).toHaveAttribute('aria-busy', 'true');
    expect(screen.queryByRole('img', { name: /The yard/ })).toBeNull();
  });

  it('shows the same skeleton on a phone', async () => {
    globalThis.__media = (q) => q.includes('max-width') && !q.includes('min-width');
    seed(null);
    await show();
    expect(screen.getByRole('status', { name: 'Reading the server…' })).toBeInTheDocument();
  });
});
