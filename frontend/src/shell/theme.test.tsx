/**
 * @file theme.test.tsx
 * @description The theme follows the system until the person picks Light or Dark (the theme choice in the account menu and the phone's More sheet), and the choice is kept on the device.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { useSettingsStore } from '@/stores/settingsStore';
import { ThemeChoice } from './ThemeChoice';
import { ThemeInitializer } from './ThemeInitializer';

const isDark = () => document.documentElement.classList.contains('dark');
const darkSystem = (query: string) => query.includes('prefers-color-scheme: dark');

beforeEach(() => {
  useSettingsStore.setState({ theme: 'system' });
  document.documentElement.classList.remove('dark');
});

describe('theme', () => {
  it('follows a dark system by default', () => {
    globalThis.__media = darkSystem;
    render(<ThemeInitializer />);
    expect(isDark()).toBe(true);
  });

  it('follows a light system by default', () => {
    render(<ThemeInitializer />);
    expect(isDark()).toBe(false);
  });

  it('switches on the choice, overriding the system, and keeps it', () => {
    globalThis.__media = darkSystem;
    render(
      <>
        <ThemeInitializer />
        <ThemeChoice />
      </>,
    );
    fireEvent.click(screen.getByRole('radio', { name: 'Light' }));
    expect(isDark()).toBe(false);
    expect(screen.getByRole('radio', { name: 'Light' })).toHaveAttribute('aria-checked', 'true');
    expect(JSON.parse(localStorage.getItem('yard-settings') ?? '{}').state.theme).toBe('light');
    fireEvent.click(screen.getByRole('radio', { name: 'Dark' }));
    expect(isDark()).toBe(true);
    fireEvent.click(screen.getByRole('radio', { name: 'System' }));
    expect(isDark()).toBe(true);
  });
});
