/**
 * @file TopCards.test.tsx
 * @description The year card and the parcel card on Overview: the year card by date, `?year=1`, close and its four lines; the parcel by Yard's last update outcome, Open with notes or the fallback, and Done.
 * Used by: the test run.
 */
import { act, fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BoxYear, YardStatus } from '@/api';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { useYearStore } from '@/stores/yearStore';
import { TopCards } from './TopCards';

vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, ...rest }: { href: string; children?: ReactNode }) => <a href={href} {...rest}>{children}</a> }));

const year: BoxYear = { year: 2026, daysUp: 361, restarts: 2, updates: { apps: 200, host: 14 }, backups: { ok: 363, failed: 2 }, apps: { total: 9, added: 3 } };
const noop = () => Promise.resolve();

function yardStatus(notes: string): YardStatus {
  return {
    version: '0.2.0',
    image: '',
    canUpdate: true,
    currentIsRelease: true,
    updateAvailable: false,
    tokenSet: false,
    updatingJob: '',
    check: { state: 'ok', latest: { version: '0.2.0', tag: 'v0.2.0', image: '', digest: '', notes, url: '', publishedAt: '' } },
    lastOutcome: { status: 'succeeded', message: '', fromImage: '', toImage: '', fromVersion: '0.1.3', toVersion: '0.2.0', startedAt: '', finishedAt: '', steps: [], jobId: 'j' },
  };
}

async function show() {
  render(<TopCards />);
  await act(async () => {});
}

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, '', '/');
  useYearStore.setState({ year, load: noop });
  useYardUpdateStore.setState({ status: null, load: noop });
});
afterEach(() => {
  vi.useRealTimers();
  globalThis.__media = () => false;
  window.history.replaceState(null, '', '/');
});

describe('YearCard', () => {
  it('is not shown on an ordinary day', async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-07-04T12:00:00') });
    await show();
    expect(screen.queryByRole('region', { name: /Your box in/ })).toBeNull();
  });

  it('is shown on 24 December with its four lines and a hidden picture, and not on 23 December', async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-23T12:00:00') });
    await show();
    expect(screen.queryByRole('region', { name: /Your box in/ })).toBeNull();
    vi.setSystemTime(new Date('2026-12-24T00:00:00'));
    await show();
    const card = screen.getByRole('region', { name: 'Your box in 2026' });
    expect(card).toHaveTextContent('361 days up · 2 planned restarts');
    expect(card).toHaveTextContent('214 updates installed');
    expect(card).toHaveTextContent('365 backups · 2 failed');
    expect(card).toHaveTextContent('9 apps · 3 added this year');
    expect(card.querySelector('[aria-hidden="true"]')).toHaveClass('h-[220px]');
  });

  it('is shown with ?year=1 at any time, 180 px tall on a phone', async () => {
    window.history.replaceState(null, '', '/?year=1');
    globalThis.__media = (q) => q.includes('max-width') && !q.includes('min-width');
    useYearStore.setState({ year: { ...year, year: new Date().getFullYear() } });
    await show();
    expect(screen.getByRole('region', { name: /Your box in/ }).querySelector('[aria-hidden="true"]')).toHaveClass('h-[180px]');
  });

  it('is gone once closed, and stays gone for that year', async () => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-28T12:00:00') });
    await show();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('region', { name: /Your box in/ })).toBeNull();
    expect(window.localStorage.getItem('yard-year-seen')).toBe('2026');
  });
});

describe('ParcelCard', () => {
  it('is hidden until Yard has updated itself to the version it runs', async () => {
    await show();
    expect(screen.queryByRole('region', { name: "What's new" })).toBeNull();
    useYardUpdateStore.setState({ status: { ...yardStatus('- x'), lastOutcome: null } });
    await show();
    expect(screen.queryAllByRole('region', { name: "What's new" })).toHaveLength(0);
  });

  it('opens to the first lines of the release notes and is put away with Done', async () => {
    useYardUpdateStore.setState({ status: yardStatus('## 0.2.0\n- Faster first load\n- Disks keep their lids\n- Third\n- Fourth') });
    await show();
    const card = screen.getByRole('region', { name: "What's new" });
    expect(card).toHaveTextContent('Yard 0.2.0 has arrived');
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(card.querySelectorAll('li')).toHaveLength(3);
    expect(card).toHaveTextContent('Faster first load');
    expect(card).not.toHaveTextContent('Fourth');
    fireEvent.click(screen.getByRole('button', { name: 'Done' }));
    expect(screen.queryByRole('region', { name: "What's new" })).toBeNull();
    expect(window.localStorage.getItem('yard-parcel-opened')).toBe('0.2.0');
  });

  it('says the version is installed, with a link to Updates, when there are no notes', async () => {
    useYardUpdateStore.setState({ status: yardStatus('Just prose.') });
    await show();
    fireEvent.click(screen.getByRole('button', { name: 'Open' }));
    expect(screen.getByText(/Yard 0.2.0 is installed/)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'See Updates' })).toHaveAttribute('href', '/host');
  });

  it('stays away when it was opened for this version', async () => {
    window.localStorage.setItem('yard-parcel-opened', '0.2.0');
    useYardUpdateStore.setState({ status: yardStatus('- x') });
    await show();
    expect(screen.queryByRole('region', { name: "What's new" })).toBeNull();
  });

  it('comes before nothing it should not: year first, parcel second', async () => {
    window.history.replaceState(null, '', '/?year=1');
    useYearStore.setState({ year: { ...year, year: new Date().getFullYear() } });
    useYardUpdateStore.setState({ status: yardStatus('- x') });
    await show();
    const [first, second] = screen.getAllByRole('region');
    expect(first).toHaveAccessibleName(/Your box in/);
    expect(second).toHaveAccessibleName("What's new");
  });
});
