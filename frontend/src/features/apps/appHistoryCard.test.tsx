/**
 * @file appHistoryCard.test.tsx
 * @description The app's CPU and memory history: an app with several containers asks for the whole app and each container, the legend names them, switching the range asks again once and going back reuses the answer.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { App, Container, History } from '@/api';
import { AppHistoryCard } from './AppHistoryCard';

const api = vi.hoisted(() => ({ getProjectHistory: vi.fn(), getContainerHistory: vi.fn() }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));

const container = (id: string, service: string) => ({ id, name: `immich-${service}-1`, service }) as Container;
const app = { slug: 'immich', name: 'Immich', kind: 'compose', project: 'immich', containers: [container('a1', 'server'), container('b2', 'database')] } as App;

function history(range: string): History {
  const points = [1000, 1300, 1600].map((t, i) => [t, 10 + i] as const);
  return { range, resolution: 'raw', step: 300, from: 1000, to: 1600, series: { cpu: points, mem: points.map(([t, v]) => [t, v * 1e6] as const) } } as unknown as History;
}

beforeEach(() => {
  vi.clearAllMocks();
  api.getProjectHistory.mockImplementation((_p: string, _s: string[], range: string) => Promise.resolve(history(range)));
  api.getContainerHistory.mockImplementation((_id: string, _s: string[], range: string) => Promise.resolve(history(range)));
});

describe('AppHistoryCard', () => {
  it('draws the whole app and each container, and switches the range', async () => {
    render(<AppHistoryCard app={app} />);
    await waitFor(() => expect(screen.getAllByText('server').length).toBeGreaterThan(0));
    expect(screen.getAllByText('Whole app').length).toBeGreaterThan(0);
    expect(screen.getAllByText('database').length).toBeGreaterThan(0);
    expect(api.getProjectHistory).toHaveBeenCalledWith('immich', ['cpu', 'mem'], '24h');
    expect(api.getContainerHistory).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('button', { name: '7 d' }));
    await waitFor(() => expect(api.getProjectHistory).toHaveBeenCalledWith('immich', ['cpu', 'mem'], '7d'));
    fireEvent.click(screen.getByRole('button', { name: '24 h' }));
    expect(api.getProjectHistory).toHaveBeenCalledTimes(2);
  });
});
