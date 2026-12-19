/**
 * @file notificationsPage.test.tsx
 * @description Host › Notifications on the settings kit: a switch saves at once with the rest as saved; a typed part (recipients) opens in place and saves with its own Save; "Send a test" sends what is typed in an open row before it is saved and shows each channel's answer; and a secret is never sent back unless it is replaced.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { NotificationSettings } from '@/api';
import { NotificationSettingsPage } from './NotificationSettingsPage';

const api = vi.hoisted(() => ({
  getNotificationSettings: vi.fn(),
  saveNotificationSettings: vi.fn(),
  testNotifications: vi.fn(),
}));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const quiet = { enabled: false, start: '22:00', end: '07:00', urgent: true };
const stored = (): NotificationSettings => ({
  email: { enabled: false, recipients: ['anna@example.com'], quiet },
  ntfy: { enabled: true, server: 'https://ntfy.sh', topic: 'yard-x', token: '***', quiet },
  notifyResolved: false,
});

/** The row's own button, which opens it in place. */
function opener(row: HTMLElement): HTMLElement {
  const [button] = within(row).getAllByRole('button');
  if (!button) throw new Error('row without a button');
  return button;
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getNotificationSettings.mockResolvedValue(stored());
  api.saveNotificationSettings.mockImplementation((s: NotificationSettings) => Promise.resolve(s));
  api.testNotifications.mockResolvedValue({ ntfy: { ok: true } });
});

describe('the notifications page', () => {
  it('saves a switch at once and keeps the token unsent', async () => {
    render(<NotificationSettingsPage />);
    fireEvent.click(await screen.findByRole('switch', { name: /Send alerts by e-mail/ }));
    await waitFor(() => expect(api.saveNotificationSettings).toHaveBeenCalledTimes(1));
    const sent = api.saveNotificationSettings.mock.calls[0]?.[0] as NotificationSettings;
    expect(sent.email.enabled).toBe(true);
    expect(sent.email.recipients).toEqual(['anna@example.com']);
    expect(sent.ntfy.token).toBe('');
  });

  it('opens the recipients in place and saves them with their own Save', async () => {
    render(<NotificationSettingsPage />);
    const row = await screen.findByTestId('row-recipients');
    fireEvent.click(opener(row));
    const box = await screen.findByRole('textbox', { name: 'Who gets the e-mails' });
    fireEvent.change(box, { target: { value: 'anna@example.com\nmark@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.saveNotificationSettings).toHaveBeenCalledTimes(1));
    const sent = api.saveNotificationSettings.mock.calls[0]?.[0] as NotificationSettings;
    expect(sent.email.recipients).toEqual(['anna@example.com', 'mark@example.com']);
  });

  it('tests what is typed before it is saved and shows each answer', async () => {
    render(<NotificationSettingsPage />);
    const row = await screen.findByTestId('row-ntfy-topic');
    fireEvent.click(opener(row));
    fireEvent.change(await screen.findByRole('textbox', { name: /^Topic/ }), { target: { value: 'yard-new' } });
    fireEvent.click(screen.getByRole('button', { name: 'Send a test' }));
    await waitFor(() => expect(api.testNotifications).toHaveBeenCalledTimes(1));
    expect((api.testNotifications.mock.calls[0]?.[0] as NotificationSettings).ntfy.topic).toBe('yard-new');
    expect(api.saveNotificationSettings).not.toHaveBeenCalled();
    expect(await screen.findByRole('list', { name: 'Test results' })).toBeInTheDocument();
  });
});
