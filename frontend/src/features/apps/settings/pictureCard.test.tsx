/**
 * @file pictureCard.test.tsx
 * @description The picture card in Settings: it shows the monogram by default, opens the picker, saves the chosen icon and tint, and offers "Use letters" once an icon is chosen; an app Yard has no record of cannot choose one.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App } from '@/api';
import { PictureCard } from './PictureCard';

const api = vi.hoisted(() => ({ setAppIcon: vi.fn(), getApp: vi.fn(), listApps: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

function app(patch: Partial<App> = {}): App {
  return { slug: 'photos', name: 'Photos', managed: true, kind: 'compose', adoptable: false, state: 'running', containers: [], healthy: 0, usage: null, version: '1', image: 'i', hostNetwork: false, gpu: false, icon: { initials: 'Ph', hue: 'blue' }, source: 'compose', ...patch };
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getApp.mockResolvedValue(app());
  api.listApps.mockResolvedValue({ apps: [], system: [], counts: {}, totals: {} });
});

describe('PictureCard', () => {
  it('saves the chosen icon and tint', async () => {
    api.setAppIcon.mockResolvedValue(app());
    render(<PictureCard app={app()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Choose icon…' }));
    fireEvent.change(await screen.findByPlaceholderText(/Search icons/), { target: { value: 'camera' } });
    fireEvent.click(await screen.findByTitle('Camera'));
    fireEvent.click(screen.getByRole('button', { name: 'Tint teal' }));
    fireEvent.click(screen.getByRole('button', { name: 'Use this picture' }));
    await waitFor(() => expect(api.setAppIcon).toHaveBeenCalledWith('photos', 'Camera', 'teal'));
  });

  it('puts the letters back', async () => {
    api.setAppIcon.mockResolvedValue(app());
    render(<PictureCard app={app({ icon: { initials: 'Ph', hue: 'teal', glyph: 'Camera' } })} />);
    fireEvent.click(screen.getByRole('button', { name: 'Use letters' }));
    await waitFor(() => expect(api.setAppIcon).toHaveBeenCalledWith('photos', '', ''));
  });

  it('is unavailable for an app without a record', () => {
    render(<PictureCard app={app({ source: undefined })} />);
    expect(screen.queryByRole('button', { name: 'Choose icon…' })).toBeNull();
  });
});
