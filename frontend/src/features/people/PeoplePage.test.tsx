/**
 * @file PeoplePage.test.tsx
 * @description The People page lists people with their role and flags, counts the hidden system accounts, offers Linux users it found for adoption, and the add form makes an admin with an authenticator key shown once.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { Person } from '@/api';
import { usePeopleStore } from '@/stores/peopleStore';
import { useSharesStore } from '@/stores/sharesStore';
import { AddPersonPanel } from './AddPersonPanel';
import { PeoplePage } from './PeoplePage';

const base: Person = {
  id: 'p1', linuxName: 'sam', name: 'Sam', email: 'sam@example.com', role: 'member', owner: false, login: 'none', loginPending: false, shareUser: 'yp-sam', uid: 1001, sudo: false, ssh: false, sshKeys: [], totp: false, note: '', adopted: false,
  flags: [], samba: 'ok', lastSeen: null, homeChangedAt: null, you: false, shares: [],
};
const jelle: Person = { ...base, id: 'p2', linuxName: 'jelle', name: 'Jelle', role: 'admin', login: 'shell', totp: true, ssh: true, sshKeys: ['k1', 'k2'], you: true };
const nina: Person = { ...base, id: 'p3', linuxName: 'nina', name: 'Nina', flags: [{ code: 'password', message: 'The Linux password was changed outside Yard.' }] };

beforeEach(() => {
  vi.restoreAllMocks();
  usePeopleStore.setState({ people: [], found: [], systemHidden: 0, loaded: false, error: null, panel: { kind: 'none' }, notice: null });
});

describe('PeoplePage', () => {
  it('lists people, flags a change made outside Yard and offers found users', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({
      people: [jelle, base, nina],
      found: [{ linuxName: 'kim', name: 'Kim', uid: 1004, shell: '/bin/bash', home: '/home/kim', canLogIn: true }],
      systemHidden: 32,
    });
    render(<PeoplePage />);
    expect(await screen.findByTestId('person-jelle')).toHaveTextContent('Admin');
    expect(screen.getByTestId('person-jelle')).toHaveTextContent('2 keys');
    expect(screen.getByTestId('person-sam')).toHaveTextContent('Member');
    expect(screen.getByTestId('person-nina')).toHaveTextContent('Changed outside Yard');
    expect(screen.getByText(/system’s own accounts \(32\) are hidden/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Adopt Kim' })).toBeInTheDocument();
    // The flag sits on the person's card with its sentence and the action that fixes it.
    expect(screen.getByTestId('person-nina')).toHaveTextContent('The Linux password was changed outside Yard.');
    expect(screen.getByTestId('person-jelle')).toHaveTextContent('Two-step sign-in');
    expect(screen.getByTestId('person-jelle')).toHaveTextContent('Linux login');
    expect(screen.getByTestId('person-jelle')).toHaveTextContent('· you');
    fireEvent.click(within(screen.getByTestId('person-nina')).getByRole('button', { name: 'Set password…' }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
  });

  it('invites a second person when you are the only one, with its own scene', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [jelle], found: [], systemHidden: 0 });
    const { container } = render(<PeoplePage />);
    expect(await screen.findByText('Only you so far')).toBeInTheDocument();
    expect(screen.getByText('Add the people who use this box; each gets their own folder.')).toBeInTheDocument();
    expect(container.querySelector('[data-empty-own]')).not.toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Add a person' }));
    expect(usePeopleStore.getState().panel).toEqual({ kind: 'add' });
  });

  it('does not say "Only you so far" with two people', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [jelle, base], found: [], systemHidden: 0 });
    render(<PeoplePage />);
    await screen.findByTestId('person-sam');
    expect(screen.queryByText('Only you so far')).toBeNull();
  });

  it('opens the add form from the header', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [jelle], found: [], systemHidden: 0 });
    render(<PeoplePage />);
    await screen.findByTestId('person-jelle');
    fireEvent.click(screen.getByRole('button', { name: 'Add person' }));
    expect(usePeopleStore.getState().panel).toEqual({ kind: 'add' });
  });
});

describe('AddPersonPanel', () => {
  it('adds an admin and shows the authenticator key once', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [jelle], found: [], systemHidden: 0 });
    const create = vi.spyOn(api, 'createPerson').mockResolvedValue({
      person: { ...base, id: 'p9', linuxName: 'anna', name: 'Anna', role: 'admin' },
      totpSecret: 'ABCDEFGHIJKLMNOP',
      otpauthUrl: 'otpauth://totp/Yard:anna?secret=ABCDEFGHIJKLMNOP',
      warnings: [],
    });
    render(<AddPersonPanel />);
    fireEvent.change(screen.getByLabelText('Sign-in name'), { target: { value: 'anna' } });
    fireEvent.change(screen.getByLabelText('E-mail'), { target: { value: 'anna@example.com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Admin' }));
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'a long enough password' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add person' }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ linuxName: 'anna', name: 'anna', email: 'anna@example.com', role: 'admin', password: 'a long enough password', note: '', shares: {}, login: 'none', sshKeys: [] }));
    expect(await screen.findByText(/authenticator/)).toBeInTheDocument();
    expect(await screen.findByTestId('totp-secret')).toHaveTextContent('Key: ABCDEFGHIJKLMNOP');
  });

  it('sends the shares picked in the form with the new person, in the same request', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [jelle], found: [], systemHidden: 0 });
    const create = vi.spyOn(api, 'createPerson').mockResolvedValue({ person: { ...base, id: 'p9', linuxName: 'mark', name: 'Mark' }, warnings: [] });
    const media = { id: 's1', name: 'Media' } as never;
    const photos = { id: 's2', name: 'Photos' } as never;
    useSharesStore.setState({ shares: [media, photos], loaded: true, load: () => Promise.resolve() });
    render(<AddPersonPanel />);
    fireEvent.change(screen.getByLabelText('Sign-in name'), { target: { value: 'mark' } });
    fireEvent.change(screen.getByLabelText('E-mail'), { target: { value: 'mark@example.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'a long enough password' } });
    fireEvent.click(within(screen.getByRole('group', { name: 'Access to Media' })).getByRole('button', { name: 'Read' }));
    fireEvent.click(screen.getByRole('button', { name: 'Add person' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(create.mock.calls[0]?.[0]).toMatchObject({ role: 'member', email: 'mark@example.com', shares: { s1: 'read' } });
    expect(create.mock.calls[0]?.[0]).not.toHaveProperty('login');
  });

  it('shows the Linux login only to admins', () => {
    render(<AddPersonPanel />);
    expect(screen.queryByRole('group', { name: 'Linux login' })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Admin' }));
    expect(screen.getByRole('group', { name: 'Linux login' })).toBeInTheDocument();
  });

  it('keeps the button off until the name and password are acceptable', () => {
    render(<AddPersonPanel />);
    const add = screen.getByRole('button', { name: 'Add person' });
    expect(add).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Sign-in name'), { target: { value: 'Not Valid' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'a long enough password' } });
    expect(add).toBeDisabled();
    expect(screen.getByText(/starting with a letter/)).toBeInTheDocument();
  });

  it('reads the access matrix again until a "Not sent yet" change has reached its app', async () => {
    vi.spyOn(api, 'listPeople').mockResolvedValue({ people: [jelle, base], found: [], systemHidden: 0 });
    const cell = (state: 'pending' | 'ok') => ({ apps: [], people: [{ id: 'p1', owner: false, apps: { drift: { role: 'member' as const, state } } }] });
    const get = vi.spyOn(api, 'getAccess').mockResolvedValueOnce(cell('pending')).mockResolvedValueOnce(cell('pending')).mockResolvedValue(cell('ok'));
    render(<PeoplePage />);
    // The first two reads (opening, and the people arriving) are pending; only the timer makes the third.
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(get).toHaveBeenCalledTimes(3), { timeout: 4500 });
    await new Promise((r) => setTimeout(r, 2300));
    expect(get).toHaveBeenCalledTimes(3); // settled: it stops asking
  }, 12000);
});
