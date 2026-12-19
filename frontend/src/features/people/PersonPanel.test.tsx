/**
 * @file PersonPanel.test.tsx
 * @description The person panel shows what was changed outside Yard and accepts it, offers the Linux login and SSH keys only to admins (with a login), saves keys, saves Files access on change, and asks for the typed name before it removes anyone.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { Person } from '@/api';
import { usePeopleStore } from '@/stores/peopleStore';
import { useSharesStore } from '@/stores/sharesStore';
import { PersonPanel } from './PersonPanel';

const sam: Person = {
  id: 'p1', linuxName: 'sam', name: 'Sam', email: 'sam@example.com', role: 'member', owner: false, login: 'none', loginPending: false, shareUser: 'yp-sam', uid: 1001, sudo: false, ssh: false, sshKeys: [], totp: false, note: '', adopted: false,
  flags: [], samba: 'ok', lastSeen: null, you: false, shares: [{ id: 's1', name: 'Media', level: 'write' }], home: '/home/sam', homeChangedAt: null,
};
const jelle: Person = { ...sam, id: 'p2', linuxName: 'jelle', name: 'Jelle', role: 'admin', login: 'shell', uid: 1000, totp: true, you: true, shares: [] };
const share = (id: string, name: string) => ({ id, name }) as never;

beforeEach(() => {
  vi.restoreAllMocks();
  vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [sam, jelle], found: [], systemHidden: 32 });
  usePeopleStore.setState({ people: [sam, jelle], found: [], systemHidden: 32, loaded: true, error: null, panel: { kind: 'none' }, notice: null });
});

describe('PersonPanel', () => {
  it('shows members their shares and no Linux login, SSH or authenticator', () => {
    useSharesStore.setState({ shares: [share('s1', 'Media'), share('s2', 'Photos')], loaded: true, load: () => Promise.resolve() });
    render(<PersonPanel person={sam} />);
    expect(within(screen.getByRole('group', { name: 'Access to Media' })).getByRole('button', { name: 'Read and write' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('group', { name: 'Access to Photos' })).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Linux login' })).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Public keys, one per line')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'New authenticator key' })).not.toBeInTheDocument();
    expect(screen.getByText(/with their name/)).toBeInTheDocument();
  });

  it('saves the whole set of shares when one choice changes', async () => {
    useSharesStore.setState({ shares: [share('s1', 'Media'), share('s2', 'Photos')], loaded: true, load: () => Promise.resolve() });
    const update = vi.spyOn(api, 'updatePerson').mockResolvedValue(sam);
    render(<PersonPanel person={sam} />);
    fireEvent.click(within(screen.getByRole('group', { name: 'Access to Photos' })).getByRole('button', { name: 'Read' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('p1', { shares: { s1: 'write', s2: 'read' } }));
  });

  it('shows an admin the Linux login, SSH keys and an authenticator key, and cannot remove oneself', () => {
    render(<PersonPanel person={jelle} />);
    expect(screen.getByRole('group', { name: 'Linux login' })).toBeInTheDocument();
    expect(screen.getByLabelText('Public keys, one per line')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'New authenticator key' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove Jelle' })).toBeDisabled();
  });

  it('keeps SSH keys out of sight without a login, and changes the login in one click', async () => {
    const noLogin: Person = { ...jelle, login: 'none', ssh: false };
    const update = vi.spyOn(api, 'updatePerson').mockResolvedValue(noLogin);
    render(<PersonPanel person={noLogin} />);
    expect(screen.queryByLabelText('Public keys, one per line')).not.toBeInTheDocument();
    fireEvent.click(within(screen.getByRole('group', { name: 'Linux login' })).getByRole('button', { name: 'Shell and sudo' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('p2', { login: 'sudo' }));
  });

  it('never offers to remove or demote the owner', () => {
    render(<PersonPanel person={{ ...jelle, you: false, owner: true }} />);
    expect(screen.getByRole('button', { name: 'Remove Jelle' })).toBeDisabled();
    expect(screen.queryByRole('group', { name: 'Role' })).not.toBeInTheDocument();
  });

  it('saves SSH keys and turns them on', async () => {
    const update = vi.spyOn(api, 'updatePerson').mockResolvedValue(jelle);
    render(<PersonPanel person={{ ...jelle, login: 'shell' }} />);
    fireEvent.change(screen.getByLabelText('Public keys, one per line'), { target: { value: 'ssh-ed25519 AAAA jelle@phone\n' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save keys' }));
    await waitFor(() => expect(update).toHaveBeenCalledWith('p2', { sshKeys: ['ssh-ed25519 AAAA jelle@phone'], sshEnabled: true }));
  });

  it('flags a change made outside Yard and accepts it', async () => {
    const flagged: Person = { ...sam, flags: [{ code: 'password', message: 'The Linux password was changed outside Yard.' }] };
    const accept = vi.spyOn(api, 'acceptChange').mockResolvedValue(sam);
    render(<PersonPanel person={flagged} />);
    expect(screen.getByRole('alert')).toHaveTextContent('Changed outside Yard');
    fireEvent.click(screen.getByRole('button', { name: 'Accept the change' }));
    await waitFor(() => expect(accept).toHaveBeenCalledWith('p1'));
  });

  it('asks to set the password again when accepting cannot fix it', () => {
    const partial: Person = { ...sam, flags: [{ code: 'partial', message: 'A password change only partly worked.' }] };
    render(<PersonPanel person={partial} />);
    expect(screen.queryByRole('button', { name: 'Accept the change' })).not.toBeInTheDocument();
    expect(screen.getByText(/Set the password again/)).toBeInTheDocument();
  });

  it('removes only after the name is typed', async () => {
    const remove = vi.spyOn(api, 'removePerson').mockResolvedValue({ filesAt: '/home/sam', warnings: [] });
    render(<PersonPanel person={sam} />);
    fireEvent.click(screen.getByRole('button', { name: 'Remove Sam' }));
    const input = await screen.findByLabelText('Type sam to confirm');
    const buttons = screen.getAllByRole('button', { name: 'Remove Sam' });
    const submit = buttons[buttons.length - 1] as HTMLElement;
    expect(submit).toBeDisabled();
    fireEvent.change(input, { target: { value: 'sam' } });
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    await waitFor(() => expect(remove).toHaveBeenCalledWith('p1', 'sam', '', {}));
    expect(usePeopleStore.getState().notice?.[0]).toBe('Sam was removed.');
  });
});
