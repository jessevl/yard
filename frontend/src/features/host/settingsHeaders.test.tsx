/**
 * @file settingsHeaders.test.tsx
 * @description The settings pages open with Frameer's settings kit's page frame, as Drift's and Reel's do: the page's neutral icon tile (hidden from screen readers), its title and its one line, and no picture above the page.
 */
import { render, screen } from '@testing-library/react';
import type { ComponentType } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { NotificationSettingsPage } from '@/features/notifications/NotificationSettingsPage';
import { AboutPage } from './AboutPage';
import { AppearancePage } from './AppearancePage';
import { HardwarePage } from './HardwarePage';
import { HostUpdatesPage } from './HostUpdatesPage';
import { PowerPage } from './PowerPage';
import { ScheduledPage } from './ScheduledPage';
import { ServicesPage } from './ServicesPage';
import { TimePage } from './TimePage';

// Nothing the pages ask the server for ever answers: the headers show while they read.
vi.mock('@/api', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/api')>();
  const never = () => new Promise<never>(() => undefined);
  const wrapped = Object.fromEntries(Object.entries(real).map(([key, value]) => [key, typeof value === 'function' && /^(get|list|save|check|start|load)[A-Z]/.test(key) ? never : value]));
  return { ...wrapped, subscribeTopic: () => () => undefined, followJobLog: () => () => undefined, followJournal: () => () => undefined };
});
vi.mock('@tanstack/react-router', async (importOriginal) => ({ ...(await importOriginal<typeof import('@tanstack/react-router')>()), Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a> }));

const PAGES: Array<[string, ComponentType, string]> = [
  ['Hardware', HardwarePage, 'Processor, memory, disks, graphics and sensors.'],
  ['Power', PowerPage, 'Restart or shut down, now or on a schedule.'],
  ['Services', ServicesPage, 'The services Yard relies on.'],
  ['Updates', HostUpdatesPage, 'The server’s packages, Docker and Yard itself.'],
  ['About', AboutPage, 'This copy of Yard and the server it runs.'],
  ['Notifications', NotificationSettingsPage, 'Where Yard sends alerts when something needs you.'],
  ['Scheduled tasks', ScheduledPage, 'Everything Yard does on a timer, in the server’s time zone.'],
  ['Appearance', AppearancePage, 'How Yard looks on this device.'],
  ['Time and language', TimePage, 'The server’s name, clock and language.'],
];

describe('settings page frames', () => {
  it.each(PAGES)('%s opens with its icon tile, title and line, and no picture', (title, Page, line) => {
    const { container } = render(<Page />);
    const frame = container.querySelector('[data-settings-page]');
    expect(frame).not.toBeNull();
    expect(screen.getByRole('heading', { level: 1, name: title })).toBeInTheDocument();
    expect(screen.getByText(line)).toBeInTheDocument();
    // The tile is the frame's first part, a neutral icon hidden from screen readers.
    expect(frame?.querySelector('header > span[aria-hidden="true"] svg')).not.toBeNull();
    expect(container.querySelector('canvas')).toBeNull();
  });
});
