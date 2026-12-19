/**
 * @file SignInPage.test.tsx
 * @description Sign-in shows the server's answer as it came: the one message for any wrong part, the rate limit, and a plain message when the server is not reached. The code field is a one-time-code field.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { ClientResponseError } from 'pocketbase';
import { describe, expect, it, vi } from 'vitest';
import * as api from '@/api';
import { useAuthStore } from '@/stores/authStore';
import { SignInPage } from './SignInPage';

function submit() {
  fireEvent.change(screen.getByLabelText('Name or e-mail'), { target: { value: 'jelle' } });
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'secret secret' } });
  fireEvent.change(screen.getByLabelText('Code from your authenticator app'), { target: { value: '123456' } });
  fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
}

describe('SignInPage', () => {
  it('holds the button back until name, password and code are filled', () => {
    render(<SignInPage />);
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Name or e-mail'), { target: { value: 'jelle' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'secret secret' } });
    fireEvent.change(screen.getByLabelText('Code from your authenticator app'), { target: { value: '123456' } });
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled();
  });

  it('keeps the session in sessionStorage when "Keep me signed in" is unchecked', async () => {
    const keep = vi.spyOn(api, 'setKeepSignedIn');
    useAuthStore.setState({ signIn: vi.fn().mockResolvedValue(undefined) });
    render(<SignInPage />);
    expect(screen.getByLabelText('Keep me signed in')).toBeChecked();
    fireEvent.click(screen.getByLabelText('Keep me signed in'));
    submit();
    await vi.waitFor(() => expect(keep).toHaveBeenCalledWith(false));
  });

  it('offers the local CA certificate before signing in', () => {
    render(<SignInPage />);
    const link = screen.getByRole('link', { name: 'Trust Yard on this device' });
    expect(link.getAttribute('href')).toContain('/api/yard/network/ca/root.crt');
    expect(link).toHaveAttribute('download');
  });

  it('asks for the code as a one-time code with a number pad', () => {
    render(<SignInPage />);
    const code = screen.getByLabelText('Code from your authenticator app');
    expect(code).toHaveAttribute('autocomplete', 'one-time-code');
    expect(code).toHaveAttribute('inputmode', 'numeric');
  });

  it('lets a member sign in with no code, and says what is missing when the server asks for one', async () => {
    const signIn = vi.fn().mockRejectedValueOnce(new ClientResponseError({ status: 401, response: { message: 'Enter the code from your authenticator.', data: { needCode: true } } })).mockResolvedValue(undefined);
    useAuthStore.setState({ signIn });
    render(<SignInPage />);
    fireEvent.change(screen.getByLabelText('Name or e-mail'), { target: { value: 'sam@example.com' } });
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'sams long password' } });
    const button = screen.getByRole('button', { name: 'Sign in' });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    expect(await screen.findByRole('alert')).toHaveTextContent('Enter the 6-digit code from your authenticator app.');
    expect(signIn).toHaveBeenCalledWith({ name: 'sam@example.com', password: 'sams long password' });
    fireEvent.change(screen.getByLabelText('Code from your authenticator app'), { target: { value: '123456' } });
    fireEvent.click(button);
    await vi.waitFor(() => expect(signIn).toHaveBeenLastCalledWith({ name: 'sam@example.com', password: 'sams long password', code: '123456' }));
  });

  it.each([
    [400, 'Name, password or code is wrong.'],
    [429, 'Too many attempts. Wait a minute and try again.'],
  ])('shows the server message of a %i as it came', async (status, message) => {
    const signIn = vi.fn().mockRejectedValue(new ClientResponseError({ status, response: { message } }));
    useAuthStore.setState({ signIn });
    render(<SignInPage />);
    submit();
    expect(await screen.findByRole('alert')).toHaveTextContent(message);
    expect(signIn).toHaveBeenCalledWith({ name: 'jelle', password: 'secret secret', code: '123456' });
    expect(screen.getByLabelText('Code from your authenticator app')).toHaveValue('');
  });

  it('says so when the server is not reached', async () => {
    useAuthStore.setState({ signIn: vi.fn().mockRejectedValue(new ClientResponseError({ status: 0 })) });
    render(<SignInPage />);
    submit();
    expect(await screen.findByRole('alert')).toHaveTextContent('Yard did not answer.');
  });

  describe('on the public sign-in name', () => {
    it('needs the code, hides the trust link and says so', () => {
      useAuthStore.setState({ gate: true });
      render(<SignInPage />);
      expect(screen.queryByRole('link', { name: 'Trust Yard on this device' })).toBeNull();
      fireEvent.change(screen.getByLabelText('Name or e-mail'), { target: { value: 'sam' } });
      fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'sams long password' } });
      expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled();
      fireEvent.change(screen.getByLabelText('Code from your authenticator app'), { target: { value: '123456' } });
      expect(screen.getByRole('button', { name: 'Sign in' })).toBeEnabled();
      useAuthStore.setState({ gate: false });
    });

    it('shows the fixed two-step line on the sign-in name only', () => {
      useAuthStore.setState({ gate: true });
      const { unmount } = render(<SignInPage />);
      expect(screen.getByText('Signing in from outside needs two-step. Set it up in Yard at home.')).toBeInTheDocument();
      unmount();
      useAuthStore.setState({ gate: false });
      render(<SignInPage />);
      expect(screen.queryByText(/Signing in from outside needs two-step/)).toBeNull();
    });
  });
});
