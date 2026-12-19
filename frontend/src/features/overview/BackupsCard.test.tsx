/**
 * @file BackupsCard.test.tsx
 * @description The Overview Backups card: a status word per destination, Retry only on a backup with a failed one (for that destination only), and the places in no backup with Review.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BackupJob, BackupsOverview, Coverage, RunView } from '@/api';
import { useBackupsStore } from '@/stores/backupsStore';
import { BackupsCard } from './BackupsCard';

vi.mock('@frameer/shell/AppLink', () => ({
  AppLink: ({ href, children, ...rest }: { href: string; children?: ReactNode }) => (
    <a href={href} {...rest}>
      {children}
    </a>
  ),
}));

const run = (status: RunView['status'], error = ''): RunView => ({
  id: 'r',
  job: 'j',
  destination: 'd',
  status,
  trigger: 'schedule',
  startedAt: '2026-11-09T02:06:00Z',
  finishedAt: '',
  changedBytes: 0,
  totalBytes: 0,
  duration: 1,
  restorePoints: 1,
  snapshots: [],
  error,
  jobId: '',
});
const job = (id: string, name: string, runs: RunView['status'][]): BackupJob => ({
  id,
  name,
  enabled: true,
  system: false,
  sources: { apps: [], folders: [], settings: true },
  destinations: runs.map((_, i) => `d${i}`),
  schedule: { kind: 'daily', time: '02:00' },
  retention: { daily: 7, weekly: 4, monthly: 6 },
  dumpMode: 'auto',
  status: {
    running: false,
    nextRun: '',
    status: runs.includes('failed') ? 'failed' : 'succeeded',
    destinations: runs.map((s, i) => ({ destination: `d${i}`, name: i ? 'Hetzner' : 'backup-usb', last: run(s, s === 'failed' ? 'refused the key' : ''), lastSuccess: null, waiting: false })),
  },
});

const overview = (jobs: BackupJob[]): BackupsOverview => ({
  destinations: [{ id: 'd0' } as never],
  jobs,
  uncovered: 3,
  recoveryKey: { confirmedAt: null, cloudDestinations: 0, warning: '' },
  pendingRestore: false,
});

beforeEach(() => {
  const coverage: Coverage = {
    uncovered: 2,
    items: [
      { kind: 'folder', ref: '/a', name: 'Games', jobs: [], covered: false, ignored: false },
      { kind: 'folder', ref: '/b', name: 'Archive', jobs: [], covered: false, ignored: false },
    ],
  };
  useBackupsStore.setState({ overview: null, coverage, load: () => Promise.resolve(), loadCoverage: () => Promise.resolve() });
});

describe('BackupsCard', () => {
  it('shows a word per destination, Retry only where one failed, and the places in no backup', () => {
    const runNow = vi.fn(() => Promise.resolve(null));
    useBackupsStore.setState({ overview: overview([job('1', 'Photos', ['succeeded', 'failed']), job('2', 'Documents', ['succeeded'])]), runNow });
    render(<BackupsCard />);
    expect(screen.getAllByRole('button', { name: /^Retry/ })).toHaveLength(1);
    expect(screen.getByText('Hetzner · failed')).toBeInTheDocument();
    expect(screen.getByText('refused the key')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry Photos' }));
    expect(runNow).toHaveBeenCalledWith('1', ['d1']);
    expect(screen.getByTestId('uncovered-line')).toHaveTextContent('Games and Archive are not backed up.');
    expect(screen.getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/backups');
  });
});
