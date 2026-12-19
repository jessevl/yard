/**
 * @file RegistriesCard.test.tsx
 * @description The Registries card lists sign-ins masked, sends the token once on save and then tests it, and tests and removes through the API. The token is never rendered.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useRegistriesStore } from '@/stores/registriesStore';
import { RegistriesCard } from './RegistriesCard';

beforeEach(() => {
  vi.restoreAllMocks();
  useRegistriesStore.setState({ registries: null, tests: {}, error: null });
});

describe('RegistriesCard', () => {
  it('lists sign-ins with the secret masked and tests one', async () => {
    vi.spyOn(api, 'listRegistries').mockResolvedValue([{ host: 'ghcr.io', username: 'jelle', secret: '********' }]);
    const test = vi.spyOn(api, 'testRegistry').mockResolvedValue({ ok: false, message: 'The registry did not accept this user name and password or token.' });
    render(<RegistriesCard />);
    expect(await screen.findByText('ghcr.io')).toBeInTheDocument();
    expect(screen.getByText('********')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Test' }));
    await waitFor(() => expect(test).toHaveBeenCalledWith('ghcr.io'));
    expect(await screen.findByText(/did not accept/)).toBeInTheDocument();
  });

  it('saves once, clears the form and tests the new sign-in', async () => {
    const list = vi.spyOn(api, 'listRegistries').mockResolvedValue([]);
    const save = vi.spyOn(api, 'saveRegistry').mockResolvedValue({ registry: { host: 'ghcr.io', username: 'jelle', secret: '********' } });
    const test = vi.spyOn(api, 'testRegistry').mockResolvedValue({ ok: true });
    render(<RegistriesCard />);
    await waitFor(() => expect(list).toHaveBeenCalled());
    fireEvent.change(screen.getByLabelText('Registry'), { target: { value: 'GHCR.io' } });
    fireEvent.change(screen.getByLabelText('User name'), { target: { value: 'jelle' } });
    fireEvent.change(screen.getByLabelText('Password or token'), { target: { value: 'ghp_secret' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save and test' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith({ host: 'GHCR.io', username: 'jelle', secret: 'ghp_secret' }));
    await waitFor(() => expect(test).toHaveBeenCalledWith('ghcr.io'));
    expect(screen.getByLabelText('Password or token')).toHaveValue('');
    expect(document.body.textContent).not.toContain('ghp_secret');
  });

  it('removes a sign-in', async () => {
    vi.spyOn(api, 'listRegistries').mockResolvedValue([{ host: 'ghcr.io', username: 'jelle', secret: '********' }]);
    const remove = vi.spyOn(api, 'removeRegistry').mockResolvedValue();
    render(<RegistriesCard />);
    fireEvent.click(await screen.findByRole('button', { name: 'Remove the sign-in for ghcr.io' }));
    await waitFor(() => expect(remove).toHaveBeenCalledWith('ghcr.io'));
  });
});
