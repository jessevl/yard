/**
 * @file useAppSelection.test.tsx
 * @description The Apps list multi-select: a click toggles, a shift-click takes the range from the last click (and un-ticks it the same way), select all and clear work, and an app that leaves the view leaves the selection.
 */
import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import { AppsColumn } from './AppsViews';
import { useAppSelection } from './useAppSelection';

const ORDER = ['a', 'b', 'c', 'd', 'e'];

function pick(slug: string): App {
  return { slug, name: slug.toUpperCase(), managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [], healthy: 0, usage: null, version: '1', image: 'i', hostNetwork: false, gpu: false, icon: { initials: 'Ab', hue: 'blue' } };
}

describe('phone list', () => {
  it('a long press chooses an app, a tap then adds one, and Esc leaves', () => {
    vi.useFakeTimers();
    function Harness() {
      const selection = useAppSelection(ORDER);
      return <AppsColumn apps={ORDER.map(pick)} menu={() => null} selection={selection} />;
    }
    render(<Harness />);
    const row = screen.getByRole('link', { name: /B/ });
    fireEvent.pointerDown(row, { clientX: 5, clientY: 5 });
    act(() => {
      vi.advanceTimersByTime(500);
    });
    fireEvent.pointerUp(row);
    fireEvent.click(row);
    expect(screen.getByRole('checkbox', { name: 'Select B' })).toBeChecked();
    fireEvent.click(screen.getByRole('link', { name: /D/ }));
    expect(screen.getByRole('checkbox', { name: 'Select D' })).toBeChecked();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('checkbox', { name: 'Select B' })).toBeNull();
    vi.useRealTimers();
  });
});

describe('useAppSelection', () => {
  it('toggles one and takes a shift range from the last click', () => {
    const { result } = renderHook(() => useAppSelection(ORDER));
    act(() => result.current.toggle('b', ORDER, false));
    act(() => result.current.toggle('d', ORDER, true));
    expect([...result.current.selected].sort()).toEqual(['b', 'c', 'd']);
    act(() => result.current.toggle('c', ORDER, false));
    expect([...result.current.selected].sort()).toEqual(['b', 'd']);
  });
  it('selects all in view and clears', () => {
    const { result } = renderHook(() => useAppSelection(ORDER));
    act(() => result.current.setAll(ORDER, true));
    expect(result.current.selected.size).toBe(5);
    act(() => result.current.clear());
    expect(result.current.selected.size).toBe(0);
  });
  it('drops an app that is no longer in view', () => {
    const { result, rerender } = renderHook(({ view }) => useAppSelection(view), { initialProps: { view: ORDER } });
    act(() => result.current.setAll(ORDER, true));
    rerender({ view: ['a', 'b'] });
    expect([...result.current.selected].sort()).toEqual(['a', 'b']);
  });
});
