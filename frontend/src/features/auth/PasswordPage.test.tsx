/**
 * @file PasswordPage.test.tsx
 * @description The own-password page sends name, current and new password and the code once, refuses two different new passwords before asking the server, and shows the server's answer as it came.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { PasswordPage } from './PasswordPage';

function fill(next = 'a brand new password', again = next) {
  fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'sam' } });
  fireEvent.change(screen.getByLabelText('Current password'), { target: { value: 'the old password' } });
  fireEvent.change(screen.getByLabelText('New password'), { target: { value: next } });
  fireEvent.change(screen.getByLabelText('New password again'), { target: { value: again } });
  fireEvent.click(screen.getByRole('button', { name: 'Change password' }));
}

beforeEach(() => vi.restoreAllMocks());

describe('PasswordPage', () => {
  it('changes the password and says so', async () => {
    const change = vi.spyOn(api, 'changeOwnPassword').mockResolvedValue();
    render(<PasswordPage />);
    fill();
    await waitFor(() => expect(change).toHaveBeenCalledWith({ name: 'sam', currentPassword: 'the old password', newPassword: 'a brand new password', code: '' }));
    expect(await screen.findByRole('status')).toHaveTextContent('Password changed');
  });

  it('does not ask the server when the two new passwords differ', () => {
    const change = vi.spyOn(api, 'changeOwnPassword').mockResolvedValue();
    render(<PasswordPage />);
    fill('a brand new password', 'another new password');
    expect(screen.getByText('The two new passwords are different.')).toBeInTheDocument();
    expect(change).not.toHaveBeenCalled();
  });

  it.each([
    [400, 'Name, password or code is wrong.'],
    [403, 'This page only works from your home network or your tailnet.'],
    [429, 'Too many attempts. Wait a minute and try again.'],
  ])('shows the server message of a %i as it came', async (status, message) => {
    vi.spyOn(api, 'changeOwnPassword').mockRejectedValue(new ClientResponseError({ status, response: { message } }));
    render(<PasswordPage />);
    fill();
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
  });
});
