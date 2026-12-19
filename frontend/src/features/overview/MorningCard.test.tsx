/**
 * @file MorningCard.test.tsx
 * @description The morning card on Overview: it shows the night's lines with time, title and level, marks itself seen at once yet stays for this visit, is gone on the next visit and after "Got it", and stays away outside 05:00 to 14:00.
 * Used by: the test run.
 */
import { act, fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ActivityEntry } from '@/api';
import { useActivityStore } from '@/stores/activityStore';
import { TopCards } from './TopCards';

vi.mock('@frameer/shell/AppLink', () => ({ AppLink: ({ href, children, ...rest }: { href: string; children?: ReactNode }) => <a href={href} {...rest}>{children}</a> }));

const entry = (id: string, h: number, level: ActivityEntry['level'] = 'info'): ActivityEntry =>
  ({ id, created: new Date(2026, 10, 2, h, 15).toISOString(), updated: '', kind: 'k', level, title: `Event ${id}`, detail: '', link: '', actor: '', count: 1 }) as ActivityEntry;

async function show() {
  const view = render(<TopCards />);
  await act(async () => {});
  return view;
}

beforeEach(() => {
  window.localStorage.clear();
  useActivityStore.setState({ items: [entry('b', 3, 'failed'), entry('a', 1)], loaded: true });
  vi.useFakeTimers({ toFake: ['Date'], now: new Date(2026, 10, 2, 8, 30) });
});
afterEach(() => {
  vi.useRealTimers();
  useActivityStore.setState({ items: [], loaded: false });
});

describe('MorningCard', () => {
  it('lists the night with times, titles and a level word, oldest first', async () => {
    await show();
    const card = screen.getByRole('region', { name: 'The morning after' });
    const rows = card.querySelectorAll('li');
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent('01:15');
    expect(rows[0]).toHaveTextContent('Event a');
    expect(rows[1]).toHaveTextContent('03:15');
    expect(rows[1]).toHaveTextContent('Failed');
    expect(card.querySelector('[aria-hidden="true"]')).not.toBeNull();
  });

  it('marks itself seen but stays for this visit, and is gone on the next', async () => {
    const { unmount } = await show();
    expect(window.localStorage.getItem('yard-morning-seen')).toBe('2026-11-02');
    expect(screen.getByRole('region', { name: 'The morning after' })).toBeInTheDocument();
    unmount();
    await show();
    expect(screen.queryByRole('region', { name: 'The morning after' })).toBeNull();
  });

  it('goes at once with Got it', async () => {
    await show();
    fireEvent.click(screen.getByRole('button', { name: 'Got it' }));
    expect(screen.queryByRole('region', { name: 'The morning after' })).toBeNull();
  });

  it('links the rest to Activity', async () => {
    useActivityStore.setState({ items: Array.from({ length: 7 }, (_, i) => entry(`e${i}`, 1 + (i % 5))) });
    await show();
    expect(screen.getByRole('link', { name: 'and 2 more' })).toHaveAttribute('href', '/activity');
  });

  it('stays away in the afternoon and without a night', async () => {
    vi.setSystemTime(new Date(2026, 10, 2, 14, 0));
    await show();
    expect(screen.queryByRole('region', { name: 'The morning after' })).toBeNull();
    vi.setSystemTime(new Date(2026, 10, 2, 9, 0));
    useActivityStore.setState({ items: [] });
    await show();
    expect(screen.queryByRole('region', { name: 'The morning after' })).toBeNull();
  });
});
