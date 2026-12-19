/**
 * @file AccountStep.test.tsx
 * @description The setup's account step: it shows the key and refuses to send a form with mistakes, naming each one next to its field; a good form goes to the server with the setup token.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useAuthStore } from '@/stores/authStore';
import { AccountStep } from './AccountStep';

const start = { setupToken: 'tok', totpSecret: 'JBSWY3DPEHPK3PXP', otpauthUrl: 'otpauth://totp/Yard:admin?secret=JBSWY3DPEHPK3PXP&issuer=Yard' };

function fill(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('AccountStep', () => {
  it('shows the key in groups and as a QR code', async () => {
    render(<AccountStep start={start} onBack={() => undefined} onDone={() => undefined} />);
    expect(screen.getByText('JBSW')).toBeInTheDocument();
    expect(await screen.findByAltText(/QR code/)).toBeInTheDocument();
  });

  it('names the mistakes and sends nothing', () => {
    const completeSetup = vi.fn();
    useAuthStore.setState({ completeSetup });
    render(<AccountStep start={start} onBack={() => undefined} onDone={() => undefined} />);
    fill('Name', 'Root');
    fill('Password', 'short');
    fill('Password again', 'shorter');
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    expect(screen.getByLabelText('Name')).toHaveValue('root');
    expect(screen.getByLabelText('Name')).toHaveAccessibleDescription(/That name belongs to the system/);
    expect(screen.getByLabelText('Password')).toHaveAccessibleDescription(/Use at least 10 characters./);
    expect(screen.getByText('The two passwords are not the same.')).toBeInTheDocument();
    expect(screen.getByText('Enter the 6-digit code from your authenticator app.')).toBeInTheDocument();
    expect(screen.getByLabelText('E-mail')).toHaveAccessibleDescription(/Enter an e-mail address/);
    expect(screen.getByLabelText('Name')).toHaveFocus();
    expect(completeSetup).not.toHaveBeenCalled();
  });

  it('sends a good form with the setup token and goes on', async () => {
    const completeSetup = vi.fn().mockResolvedValue(undefined);
    const onDone = vi.fn();
    useAuthStore.setState({ completeSetup });
    render(<AccountStep start={start} onBack={() => undefined} onDone={onDone} />);
    fill('Name', 'jelle');
    fill('E-mail', 'jelle@example.com');
    fill('Password', 'correct horse');
    fill('Password again', 'correct horse');
    fill('Code from the app', '123 456');
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(completeSetup).toHaveBeenCalledWith({ setupToken: 'tok', name: 'jelle', email: 'jelle@example.com', password: 'correct horse', totpCode: '123456' });
  });
});
