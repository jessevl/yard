/**
 * @file signedOut.axe.test.tsx
 * @description Axe finds no violations on Yard's signed-out screens (sign-in, own-password page, first screen of the first-run wizard) in the light and the dark theme. jsdom draws nothing, so colour contrast cannot be computed here and Frameer's helper switches that rule off; contrast stays a browser check.
 */
import type { ReactNode } from 'react';
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setBackupsClient, setDisksClient } from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { useWizardStore } from '@/stores/wizardStore';
import { axeViolations } from '@frameer/test/axe';
import { SetupWizard } from '@/features/firstrun/SetupWizard';
import { PasswordPage } from './PasswordPage';
import { SignInPage } from './SignInPage';

vi.mock('@tanstack/react-router', () => ({ Link: ({ children, to }: { children: ReactNode; to: string }) => <a href={to}>{children}</a> }));

const api = vi.hoisted(() => ({ getHealth: vi.fn(), getIdentity: vi.fn(), patchWizard: vi.fn(), getNetworkStatus: vi.fn(), getTailscale: vi.fn() }));
vi.mock('@/api', async (original) => ({ ...(await original<typeof import('@/api')>()), ...api }));

const todo = { name: 'todo', disks: 'todo', bring: 'todo', reach: 'todo', backups: 'todo', app: 'todo' } as const;

beforeEach(() => {
  api.getHealth.mockResolvedValue({ status: 'ok', version: '0.3.0' });
  api.getIdentity.mockResolvedValue({ hostname: 'orchard', prettyName: 'Orchard', timezone: 'UTC', timezones: ['UTC'] });
  setDisksClient({ list: () => Promise.resolve(null), apply: vi.fn(), setUse: vi.fn() });
  setBackupsClient({ recoveryKey: () => Promise.resolve(null), confirmRecoveryKey: () => Promise.resolve() });
  useWizardStore.setState({ loaded: true, finished: false, steps: { ...todo }, draft: null, error: null });
  useAuthStore.setState({ phase: 'setup' });
});

afterEach(() => {
  cleanup();
  document.documentElement.classList.remove('dark');
});

const screens: [string, () => ReactNode][] = [
  ['sign-in', () => <SignInPage />],
  ['own password', () => <PasswordPage />],
  ['first-run wizard', () => <SetupWizard />],
];

describe.each(['light', 'dark'])('signed-out screens in the %s theme', (theme) => {
  it.each(screens)('%s has no axe violations', async (_name, ui) => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    render(ui());
    await screen.findByRole('heading', { level: 1 });
    expect(await axeViolations()).toEqual([]);
  });
});
