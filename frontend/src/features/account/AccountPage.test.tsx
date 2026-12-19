/**
 * @file AccountPage.test.tsx
 * @description Your account, from the settings kit: the name and the e-mail each open in place and save on their own, the password row opens to the current one and the new one twice, all through the account endpoint; a member turns two-step on with a code from the new key and off with password and code, an admin cannot turn it off, and the shares show how to connect with the share user name.
 */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import type { Account } from '@/api';
import { AccountPage } from './AccountPage';

const member: Account = { id: 'm1', name: 'Sam', signInName: 'sam', email: 'sam@example.com', role: 'member', owner: false, twoStep: false, login: 'none' };

beforeEach(() => {
  vi.restoreAllMocks();
  vi.spyOn(api, 'getAccount').mockResolvedValue(member);
  vi.spyOn(api, 'getSuiteSwitcher').mockResolvedValue({ apps: [] });
  vi.spyOn(api, 'getMyShares').mockResolvedValue({
    shares: [{ name: 'Media', level: 'write', windows: '\\\\orchard\\Media', mac: 'smb://orchard.local/Media' }],
    username: 'sam',
    samba: 'ok',
  });
});

describe('AccountPage', () => {
  it('shows the shares with how to connect and the user name to type', async () => {
    render(<AccountPage />);
    expect(await screen.findByText('Media')).toBeInTheDocument();
    expect(screen.getByText('\\\\orchard\\Media')).toBeInTheDocument();
    expect(screen.getByText('smb://orchard.local/Media')).toBeInTheDocument();
    expect(screen.getByText('sam')).toBeInTheDocument();
  });

  it('saves the name and the e-mail, each on its own', async () => {
    const patch = vi.spyOn(api, 'patchAccount').mockResolvedValueOnce({ ...member, name: 'Sammy' }).mockResolvedValueOnce({ ...member, name: 'Sammy', email: 'sammy@example.com' });
    render(<AccountPage />);
    const nameRow = await screen.findByTestId('row-name');
    fireEvent.click(within(nameRow).getByRole('button', { name: /^Name/ }));
    fireEvent.change(within(nameRow).getByRole('textbox', { name: 'Name' }), { target: { value: 'Sammy' } });
    fireEvent.click(within(nameRow).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(patch).toHaveBeenCalledWith({ name: 'Sammy' }));
    expect(await within(nameRow).findByText('Sammy')).toBeInTheDocument();
    const emailRow = screen.getByTestId('row-email');
    fireEvent.click(within(emailRow).getByRole('button', { name: /^E-mail/ }));
    fireEvent.change(within(emailRow).getByRole('textbox', { name: 'E-mail' }), { target: { value: 'sammy@example.com' } });
    fireEvent.click(within(emailRow).getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(patch).toHaveBeenLastCalledWith({ email: 'sammy@example.com' }));
  });

  it('changes the password only with the current one and the new one twice', async () => {
    const patch = vi.spyOn(api, 'patchAccount').mockResolvedValue(member);
    render(<AccountPage />);
    fireEvent.click(within(await screen.findByTestId('row-password')).getByRole('button', { name: /^Password/ }));
    await screen.findByLabelText('Current password');
    const change = screen.getByRole('button', { name: 'Change password' });
    expect(change).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Current password'), { target: { value: 'the old password' } });
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'a brand new password' } });
    fireEvent.change(screen.getByLabelText('New password again'), { target: { value: 'something else entirely' } });
    expect(change).toBeDisabled();
    fireEvent.change(screen.getByLabelText('New password again'), { target: { value: 'a brand new password' } });
    fireEvent.click(change);
    await waitFor(() => expect(patch).toHaveBeenCalledWith({ currentPassword: 'the old password', newPassword: 'a brand new password' }));
  });

  it('turns two-step on with a code from the new key', async () => {
    vi.spyOn(api, 'startTwoStep').mockResolvedValue({ totpSecret: 'ABCDEFGHIJKLMNOP', otpauthUrl: 'otpauth://totp/Yard:sam?secret=ABCDEFGHIJKLMNOP' });
    const confirm = vi.spyOn(api, 'confirmTwoStep').mockResolvedValue({ ...member, twoStep: true });
    render(<AccountPage />);
    fireEvent.click(within(await screen.findByTestId('row-two-step')).getByRole('button', { name: /^Two-step sign-in/ }));
    fireEvent.click(await screen.findByRole('button', { name: 'Turn on…' }));
    expect(await screen.findByTestId('totp-secret')).toHaveTextContent('ABCD');
    fireEvent.change(screen.getByLabelText('Code from your app'), { target: { value: '123 456' } });
    fireEvent.click(screen.getByRole('button', { name: 'Turn on' }));
    await waitFor(() => expect(confirm).toHaveBeenCalledWith('123456'));
    // The row closes and says it is on; opened again, it offers to turn it off.
    const row = screen.getByTestId('row-two-step');
    await waitFor(() => expect(row).toHaveTextContent('On'));
    fireEvent.click(within(row).getByRole('button', { name: /^Two-step sign-in/ }));
    expect(await screen.findByRole('button', { name: 'Turn off' })).toBeInTheDocument();
  });

  it('turns two-step off with the password and a code', async () => {
    vi.mocked(api.getAccount).mockResolvedValue({ ...member, twoStep: true });
    const stop = vi.spyOn(api, 'stopTwoStep').mockResolvedValue(member);
    render(<AccountPage />);
    fireEvent.click(within(await screen.findByTestId('row-two-step')).getByRole('button', { name: /^Two-step sign-in/ }));
    fireEvent.change(screen.getByLabelText('Confirm with your password'), { target: { value: 'the old password' } });
    fireEvent.change(screen.getByLabelText('Code from your app'), { target: { value: '654321' } });
    fireEvent.click(screen.getByRole('button', { name: 'Turn off' }));
    await waitFor(() => expect(stop).toHaveBeenCalledWith('the old password', '654321'));
  });

  it('gives an admin no way to turn two-step off', async () => {
    vi.mocked(api.getAccount).mockResolvedValue({ ...member, role: 'admin', twoStep: true });
    render(<AccountPage />);
    expect(await screen.findByText(/Admins always sign in with a code/)).toBeInTheDocument();
    expect(within(screen.getByTestId('row-two-step')).queryByRole('button')).toBeNull();
    expect(screen.queryByRole('button', { name: /Turn off/ })).toBeNull();
  });
});
