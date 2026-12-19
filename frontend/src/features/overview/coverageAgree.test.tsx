/**
 * @file coverageAgree.test.tsx
 * @description The example box has 15 places no backup covers (and two skipped): the Overview's two cards and the Backups page say the same number in the same words, and the Overview's disk sentence cannot contradict them.
 */
import { render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupsOverview, CoverageItem } from '@/api';
import { CoverageBanner } from '@/features/backups/CoverageBanner';
import { useBackupsStore } from '@/stores/backupsStore';
import { BackupsCard } from './BackupsCard';
import { dataSummary } from './dataSummary';

vi.mock('@frameer/shell/AppLink', () => ({
  AppLink: ({ href, children, ...rest }: { href: string; children?: ReactNode }) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));
vi.mock('@/lib/useStorageMap', () => ({ useStorageMap: () => ({ map: null }) }));

const names = ['Photos share', 'Games', 'AdGuard Home', 'Drift', 'Home Assistant', 'Jellyfin', 'Immich', 'Paperless', 'Reel', 'Harbour', 'Lighthouse', 'Wiki', 'Music', 'Scans', 'Archive'];
const items: CoverageItem[] = [
  ...names.map((name) => ({ kind: 'folder' as const, ref: `/${name}`, name, jobs: [], covered: false, ignored: false })),
  { kind: 'folder', ref: '/skip', name: 'Temp', jobs: [], covered: false, ignored: true },
  { kind: 'folder', ref: '/ok', name: 'Documents', jobs: ['Documents'], covered: true, ignored: false },
];
const overview = { destinations: [{ id: 'd0' }], jobs: [], uncovered: 15, recoveryKey: { confirmedAt: null, cloudDestinations: 0, warning: '' }, pendingRestore: false } as unknown as BackupsOverview;

beforeEach(() => {
  useBackupsStore.setState({ overview, coverage: { uncovered: 15, items }, load: () => Promise.resolve(), loadCoverage: () => Promise.resolve() });
});

describe('the count of places not backed up', () => {
  it('is the same on the Overview card, the Backups page and the Overview disk sentence', () => {
    const { unmount } = render(<BackupsCard />);
    expect(screen.getByTestId('uncovered-line')).toHaveTextContent('15 places not backed up, among them Photos share, Games and AdGuard Home.');
    unmount();
    render(<CoverageBanner items={items} onAdd={() => undefined} />);
    expect(screen.getByRole('region', { name: 'Not backed up' })).toHaveTextContent('15 places not backed up');
    // The storage map counted only 9 of them; the sentence on the Overview is built from the same list as the others.
    const summary = dataSummary({ sentence: 'The Photos share, Games and 7 more are not backed up.', worst: 'uncovered' }, items);
    expect(summary.sentence).toBe('15 places not backed up, among them Photos share, Games and AdGuard Home.');
  });
  it('leaves a failing backup as the map says it', () => {
    const failing = { sentence: 'The Hetzner backup is failing.', worst: 'failing' };
    expect(dataSummary(failing, items)).toBe(failing);
  });
});
