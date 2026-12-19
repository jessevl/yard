/**
 * @file AccessMatrix.test.tsx
 * @description The Access matrix and a person's Apps panel: a change shows at once and is saved with exactly the roles chosen, a failed save puts the cell back with the message, undo restores the last change, the owner's cells are fixed, members read "Admins only" for the Linux login, a person whose change was not sent shows it, an app that predates the contract says to update it, and the presets set every app.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { Access, Person } from '@/api';
import { useAccessStore } from '@/stores/accessStore';
import { useSharesStore } from '@/stores/sharesStore';
import { AccessMatrix } from './AccessMatrix';
import { AppAccess } from './AppAccess';

const base: Person = {
  id: 'p1', linuxName: 'sam', name: 'Sam', email: 'sam@example.com', role: 'member', owner: false, login: 'none', loginPending: false, shareUser: '', uid: 0, sudo: false, ssh: false, sshKeys: [], totp: false, note: '',
  adopted: false, flags: [], samba: 'none', lastSeen: null, you: false, shares: [], homeChangedAt: null,
};
const sam = base;
const owen: Person = { ...base, id: 'p2', linuxName: 'owen', name: 'Owen', email: 'owen@example.com', role: 'admin', owner: true, login: 'sudo', you: true };

const access: Access = {
  apps: [
    { id: 'drift', name: 'Drift', state: 'deployed', roles: { admin: 'Workspace settings', member: 'Own notes and files' }, unsupported: false },
    { id: 'harbour', name: 'Harbour', state: 'deployed', roles: {}, unsupported: true },
  ],
  people: [
    { id: 'p1', owner: false, apps: { drift: { role: 'member', state: 'ok' }, harbour: { role: '', state: 'unsupported' } } },
    { id: 'p2', owner: true, apps: { drift: { role: 'owner', state: 'ok' }, harbour: { role: 'owner', state: 'unsupported' } } },
  ],
};

beforeEach(() => {
  vi.restoreAllMocks();
  useAccessStore.setState({ apps: access.apps, people: Object.fromEntries(access.people.map((p) => [p.id, p])), loaded: true, error: null, undoStep: null });
  useSharesStore.setState({ shares: [], loaded: true, load: () => Promise.resolve() });
});

describe('AccessMatrix', () => {
  it('shows a column per installed app, the owner fixed, and "Admins only" for a member', () => {
    render(<AccessMatrix people={[sam, owen]} onOpen={() => undefined} />);
    expect(screen.getByRole('columnheader', { name: /Drift/ })).toBeInTheDocument();
    expect(screen.getByText('Update Harbour to manage its people from Yard')).toBeInTheDocument();
    expect(screen.getAllByText('Owner').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText('Admins only')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Drift for Owen/ })).not.toBeInTheDocument();
  });

  it('changes a role at once, saves exactly that choice, and undoes it', async () => {
    let finish: (v: api.AccessPerson) => void = () => undefined;
    const put = vi.spyOn(api, 'putAccess').mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    render(<AccessMatrix people={[sam, owen]} onOpen={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: 'Drift for Sam: Member' }));
    const dialog = screen.getByRole('dialog', { name: 'Drift for Sam' });
    expect(within(dialog).getByText('Workspace settings')).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('radio', { name: /Admin/ }));
    // The cell already says Admin while the save is still running.
    expect(screen.getByRole('button', { name: 'Drift for Sam: Admin' })).toBeInTheDocument();
    expect(screen.getByText('Not sent yet')).toBeInTheDocument();
    expect(put).toHaveBeenCalledWith('p1', { drift: 'admin' });
    finish({ id: 'p1', owner: false, apps: { drift: { role: 'admin', state: 'ok' } } });
    await waitFor(() => expect(screen.queryByText('Not sent yet')).not.toBeInTheDocument());
    put.mockResolvedValue({ id: 'p1', owner: false, apps: { drift: { role: 'member', state: 'ok' } } });
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
    await waitFor(() => expect(put).toHaveBeenLastCalledWith('p1', { drift: 'member' }));
    expect(screen.getByRole('button', { name: 'Drift for Sam: Member' })).toBeInTheDocument();
  });

  it('puts the cell back and says why when the save fails', async () => {
    vi.spyOn(api, 'putAccess').mockRejectedValue(new Error('down'));
    render(<AccessMatrix people={[sam, owen]} onOpen={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: 'Drift for Sam: Member' }));
    fireEvent.click(screen.getByRole('radio', { name: /No access/ }));
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Yard could not save that change.'));
    expect(screen.getByRole('button', { name: 'Drift for Sam: Member' })).toBeInTheDocument();
  });

  it('closes the popover with Escape', () => {
    render(<AccessMatrix people={[sam, owen]} onOpen={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: 'Drift for Sam: Member' }));
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.queryByRole('dialog', { name: 'Drift for Sam' })).not.toBeInTheDocument();
  });

  it('sets the shares of a person in the Files popover', async () => {
    useSharesStore.setState({ shares: [{ id: 's1', name: 'Media' } as never], loaded: true, load: () => Promise.resolve() });
    const update = vi.spyOn(api, 'updatePerson').mockResolvedValue(sam as never);
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [sam], found: [], systemHidden: 0 });
    render(<AccessMatrix people={[sam, owen]} onOpen={() => undefined} />);
    fireEvent.click(screen.getByRole('button', { name: /Files for Sam/ }));
    fireEvent.click(within(screen.getByRole('group', { name: 'Access to Media' })).getByRole('button', { name: 'Read and write' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('p1', { shares: { s1: 'write' } }));
  });
});

describe('AppAccess (the person panel)', () => {
  it('offers the two presets and saves every supported app', async () => {
    const put = vi.spyOn(api, 'putAccess').mockResolvedValue({ id: 'p1', owner: false, apps: {} });
    render(<AppAccess person={sam} />);
    expect(screen.getByText('Update Harbour to manage its people from Yard')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Admin everywhere' }));
    await waitFor(() => expect(put).toHaveBeenCalledWith('p1', { drift: 'admin' }));
    fireEvent.click(within(screen.getByRole('group', { name: 'Drift for Sam' })).getByRole('button', { name: 'No access' }));
    await waitFor(() => expect(put).toHaveBeenLastCalledWith('p1', { drift: 'none' }));
  });

  it('fixes the owner and offers no presets', () => {
    render(<AppAccess person={owen} />);
    expect(screen.getAllByText('Owner').length).toBeGreaterThan(0);
    expect(screen.queryByRole('button', { name: 'Admin everywhere' })).not.toBeInTheDocument();
  });
});
