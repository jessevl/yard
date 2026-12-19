/**
 * @file useSelectedRow.test.tsx
 * @description The ?open=<id> selection: it reads the id raw (digits stay a string), select writes it and opens the side panel, clear removes it, other params survive, a link that arrives with ?open= opens the panel, and hiding the panel drops the selection.
 */
import { act, render, screen } from '@testing-library/react';
import { RouterProvider, createMemoryHistory, createRootRoute, createRouter } from '@tanstack/react-router';
import { beforeEach, describe, expect, it } from 'vitest';
import { useUIStore } from '@/stores/uiStore';
import { useSelectedRow } from './useSelectedRow';

function Probe() {
  const { id, select, clear } = useSelectedRow();
  return (
    <div>
      <output aria-label="id">{id ?? 'none'}</output>
      <button type="button" onClick={() => select('0123456789012')}>
        pick
      </button>
      <button type="button" onClick={clear}>
        clear
      </button>
    </div>
  );
}

async function renderAt(path: string) {
  const history = createMemoryHistory({ initialEntries: [path] });
  const router = createRouter({ routeTree: createRootRoute({ component: Probe }), history });
  await act(async () => {
    render(<RouterProvider router={router} />);
  });
  return history;
}

beforeEach(() => useUIStore.setState({ sidePanelOpen: false }));

describe('useSelectedRow', () => {
  it('selects into the URL, keeps other params, opens the panel and clears again', async () => {
    const history = await renderAt('/?tab=a');
    expect(screen.getByLabelText('id')).toHaveTextContent('none');
    await act(async () => screen.getByText('pick').click());
    expect(history.location.search).toContain('tab=a');
    expect(history.location.search).toContain('open=0123456789012');
    expect(screen.getByLabelText('id')).toHaveTextContent('0123456789012');
    expect(useUIStore.getState().sidePanelOpen).toBe(true);
    await act(async () => screen.getByText('clear').click());
    expect(history.location.search).toBe('?tab=a');
    expect(screen.getByLabelText('id')).toHaveTextContent('none');
  });

  it('opens the panel for a link that arrives with ?open=', async () => {
    await renderAt('/?open=abc');
    expect(screen.getByLabelText('id')).toHaveTextContent('abc');
    expect(useUIStore.getState().sidePanelOpen).toBe(true);
  });

  it('drops the selection when the panel is hidden', async () => {
    const history = await renderAt('/?open=abc');
    await act(async () => useUIStore.getState().setSidePanelOpen(false));
    expect(history.location.search).toBe('');
    expect(screen.getByLabelText('id')).toHaveTextContent('none');
  });
});
