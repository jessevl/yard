/**
 * @file AppRows.hover.test.tsx
 * @description Overview's app rows (the Apps card and the phone list) set the picture store's hovered app on pointer enter and focus, and clear it on leave and blur, so the yard lifts that bay's top container.
 * Used by: the test run.
 */
import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { app } from '@/pictures/yard/fixtures';
import { usePictureStore } from '@/stores/pictureStore';
import { AppList, AppsCard } from './OverviewCards';

const apps = [app('immich'), app('paperless')];
const hovered = () => usePictureStore.getState().hoveredApp;

afterEach(() => act(() => usePictureStore.getState().setHoveredApp(null)));

describe('Apps card rows', () => {
  it('set the hovered app on pointer enter and clear it on leave', () => {
    render(<AppsCard apps={apps} total={2} containers={2} />);
    fireEvent.pointerEnter(screen.getByTestId('app-row-immich'));
    expect(hovered()).toBe('immich');
    fireEvent.pointerEnter(screen.getByTestId('app-row-paperless'));
    expect(hovered()).toBe('paperless');
    fireEvent.pointerLeave(screen.getByTestId('app-row-paperless'));
    expect(hovered()).toBeNull();
  });

  it('follow the keyboard: focus sets it, blur clears it', () => {
    render(<AppsCard apps={apps} total={2} containers={2} />);
    const link = screen.getByRole('link', { name: 'Immich' });
    fireEvent.focus(link);
    expect(hovered()).toBe('immich');
    fireEvent.blur(link);
    expect(hovered()).toBeNull();
  });

  it('let go of the lift when a hovered row goes away', () => {
    const { unmount } = render(<AppsCard apps={apps} total={2} containers={2} />);
    fireEvent.pointerEnter(screen.getByTestId('app-row-immich'));
    unmount();
    expect(hovered()).toBeNull();
  });
});

describe('the phone app list', () => {
  it('sets and clears it for pointer and keyboard', () => {
    render(<AppList apps={apps} />);
    const link = screen.getByRole('link', { name: /Paperless/ });
    fireEvent.pointerEnter(link);
    expect(hovered()).toBe('paperless');
    fireEvent.pointerLeave(link);
    expect(hovered()).toBeNull();
    fireEvent.focus(link);
    expect(hovered()).toBe('paperless');
    fireEvent.blur(link);
    expect(hovered()).toBeNull();
  });
});
