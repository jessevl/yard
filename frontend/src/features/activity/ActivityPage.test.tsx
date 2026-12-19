/**
 * @file ActivityPage.test.tsx
 * @description The activity filters by level and by who on the loaded entries, and an entry shows its repeats and actor in the panel.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ActivityEntry } from '@/api';
import { useActivityStore } from '@/stores/activityStore';
import { ActivityPage } from './ActivityPage';
import { ActivityPanel } from './ActivityPanel';
import { filterActivity } from './activityText';

const entry = (patch: Partial<ActivityEntry>): ActivityEntry => ({ id: 'e1', created: '2026-10-22T10:00:00Z', updated: '2026-10-22T10:02:00Z', kind: 'container.restart', level: 'info', title: 'Immich restarted', detail: '', link: '/apps/immich', actor: 'system', count: 1, ...patch });
const items = [entry({ id: 'e1' }), entry({ id: 'e2', title: 'Backup nightly ran', actor: 'schedule:nightly', level: 'watch' }), entry({ id: 'e3', title: 'Paperless crashed', level: 'failed', count: 3 })];

describe('activity', () => {
  beforeEach(() => {
    useActivityStore.setState({ items, next: '', loaded: true, loadingMore: false, error: null, load: async () => undefined });
  });

  it('filters by level and by who', () => {
    expect(filterActivity(items, { level: 'failed' }).map((e) => e.id)).toEqual(['e3']);
    expect(filterActivity(items, { actor: 'schedule' }).map((e) => e.id)).toEqual(['e2']);
    expect(filterActivity(items, { level: 'watch', actor: 'system' })).toEqual([]);
  });

  it('narrows the list from the selects and clears them', () => {
    render(<ActivityPage />);
    expect(screen.getByText('Immich restarted')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('Done by'), { target: { value: 'schedule' } });
    expect(screen.queryByText('Immich restarted')).toBeNull();
    expect(screen.getByText('Backup nightly ran')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(screen.getByText('Immich restarted')).toBeTruthy();
  });

  it('shows repeats in the panel', () => {
    render(<ActivityPanel entry={items[2] as ActivityEntry} />);
    expect(screen.getByText('3 times')).toBeTruthy();
    expect(screen.getByText('Yard')).toBeTruthy();
  });
});
