/**
 * @file DestinationAzure.test.tsx
 * @description The Azure Blob Storage destination form: its own choice card, the account key or SAS token as a choice of one, plain messages for every field, one pointer to the portal, "Other Azure cloud" for the endpoint suffix, the request it builds (only the chosen credential), and that a saved key is never shown and an empty field keeps it.
 */
import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Destination } from '@/api';
import { azureProblem, emptyAzure } from '@/lib/azureForm';
import { recoverInput, recoverProblem, emptyRecoverDraft } from '@/lib/recoverForm';
import { useBackupsStore } from '@/stores/backupsStore';
import { DestinationDialog } from './DestinationDialog';
import { destinationInput, destinationProblem, draftOfDestination, emptyDestination } from './destinationForm';

const KEY = 'dGhpcyBpcyBhIGZha2UgYXp1cmUgYWNjb3VudCBrZXkgZm9yIHRlc3RzIG9ubHksIG5vdCByZWFsIQ==';
const SAS = 'sv=2022-11-02&ss=b&srt=sco&sp=rwdlac&se=2027-01-01T00:00:00Z&sig=abc%2BDEF%3D';

const saved: Destination = {
  id: 'd9', name: 'Azure', kind: 'azure', config: { account: 'myhomebackup', container: 'yard-backup', folder: 'home', auth: 'key' }, hasCredentials: true, ownPassword: false,
  initialisedAt: '', lastCheck: null, usage: null, available: true, reason: '', jobs: 0, gone: false, address: 'myhomebackup/yard-backup/home',
};

function filled() {
  return { ...emptyDestination('azure'), name: 'Azure', account: 'myhomebackup', container: 'yard-backup', accountKey: KEY };
}

afterEach(() => vi.restoreAllMocks());

describe('Azure destination drafts', () => {
  it('says what is wrong with each field in a sentence', () => {
    const d = filled();
    expect(destinationProblem(d, false)).toBeNull();
    expect(destinationProblem({ ...d, account: 'My-Account' }, false)).toMatch(/storage account name/);
    expect(destinationProblem({ ...d, account: 'ab' }, false)).toMatch(/3 to 24/);
    expect(destinationProblem({ ...d, container: 'Yard' }, false)).toMatch(/container name/);
    expect(destinationProblem({ ...d, container: 'yard--x' }, false)).toMatch(/single hyphens/);
    expect(destinationProblem({ ...d, folder: 'a/../b' }, false)).toMatch(/folder inside the container/);
    expect(destinationProblem({ ...d, folder: 'my backups' }, false)).toMatch(/no spaces/);
    expect(destinationProblem({ ...d, endpointSuffix: 'evil.com/x' }, false)).toMatch(/endpoint suffix/);
    expect(destinationProblem({ ...d, accountKey: '' }, false)).toMatch(/Enter the account key/);
    expect(destinationProblem({ ...d, accountKey: 'not a key!' }, false)).toMatch(/does not look right/);
    const sas = { ...d, azureAuth: 'sas' as const, accountKey: '' };
    expect(destinationProblem(sas, false)).toMatch(/Paste the SAS token/);
    expect(destinationProblem({ ...sas, sasToken: 'https://a.blob.core.windows.net/c?' + SAS }, false)).toMatch(/starts with sv=/);
    expect(destinationProblem({ ...sas, sasToken: 'sv=1&sig=a b' }, false)).toMatch(/without spaces/);
    expect(destinationProblem({ ...sas, sasToken: 'sp=r' }, false)).toMatch(/starts with sv=/);
    expect(destinationProblem({ ...sas, sasToken: `?${SAS}` }, false)).toBeNull();
    expect(azureProblem({ ...emptyAzure(), account: 'abc', container: 'abc', endpointSuffix: 'core.chinacloudapi.cn', accountKey: KEY }, false)).toBeNull();
    expect(azureProblem({ ...emptyAzure(), account: 'abc', container: 'abc', endpointSuffix: 'test.localhost:17540', accountKey: KEY }, false)).toMatch(/custom endpoint/);
    expect(azureProblem({ ...emptyAzure(), account: 'abc', container: 'abc', endpointSuffix: 'test.localhost:17540', customEndpoint: true, accountKey: KEY }, false)).toBeNull();
  });

  it('sends only the chosen credential, trimmed, and the default cloud as no suffix', () => {
    const d = { ...filled(), account: ' myhomebackup ', folder: '/home/', endpointSuffix: 'Core.Windows.net' };
    expect(destinationInput(d, false)).toEqual({
      name: 'Azure', kind: 'azure', config: { account: 'myhomebackup', container: 'yard-backup', folder: 'home' }, credentials: { accountKey: KEY },
    });
    // A leftover from the other choice is not sent.
    const both = { ...filled(), azureAuth: 'sas' as const, sasToken: `?${SAS}` };
    expect(destinationInput(both, false).credentials).toEqual({ sasToken: SAS });
    const other = { ...filled(), endpointSuffix: 'core.chinacloudapi.cn' };
    expect(destinationInput(other, false).config).toEqual(expect.objectContaining({ endpointSuffix: 'core.chinacloudapi.cn' }));
  });

  it('an edit keeps the saved key, and asks for the new one when the choice changes', () => {
    const d = draftOfDestination(saved);
    expect(d.accountKey).toBe('');
    expect(d.savedAuth).toBe('key');
    expect(destinationProblem(d, true)).toBeNull();
    expect(destinationInput(d, true)).toEqual({ name: 'Azure', config: { account: 'myhomebackup', container: 'yard-backup', folder: 'home' }, credentials: undefined });
    expect(destinationProblem({ ...d, azureAuth: 'sas' }, true)).toMatch(/Paste the SAS token/);
  });

  it('builds the first-run restore request for Azure', () => {
    const d = { ...emptyRecoverDraft(), recoveryKey: 'AAAA', kind: 'azure' as const, account: 'myhomebackup', container: 'yard-backup', azureAuth: 'sas' as const, sasToken: SAS };
    expect(recoverProblem(d)).toBeNull();
    expect(recoverProblem({ ...d, sasToken: '' })).toMatch(/Paste the SAS token/);
    expect(recoverInput(d).destination).toEqual({ name: 'recovery', kind: 'azure', config: { account: 'myhomebackup', container: 'yard-backup', folder: '' }, credentials: { sasToken: SAS } });
  });
});

describe('Azure destination dialog', () => {
  it('offers Azure Blob Storage as its own choice and shows account, container, folder and the key choice', () => {
    render(<DestinationDialog onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('radio', { name: 'Azure Blob Storage' }));
    for (const label of ['Storage account', 'Container', 'Folder in the container', 'Account key']) expect(screen.getByLabelText(label)).toBeInTheDocument();
    expect(screen.getByText(/Storage account → Security \+ networking → Access keys/)).toBeInTheDocument();
    expect(screen.queryByLabelText('SAS token')).toBeNull();
    expect(screen.getByLabelText('Account key')).toHaveAttribute('type', 'password');
    // The choice is one or the other: picking SAS swaps the field.
    fireEvent.click(screen.getByRole('button', { name: 'SAS token' }));
    expect(screen.getByLabelText('SAS token')).toBeInTheDocument();
    expect(screen.queryByLabelText('Account key')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Account key' }));
    expect(screen.getByLabelText('Account key')).toBeInTheDocument();
    // The endpoint suffix is only behind "Other Azure cloud".
    expect(screen.getByText('Other Azure cloud').closest('details')).not.toHaveAttribute('open');
    expect(screen.getByText(/recovery key is needed to read them/)).toBeInTheDocument();
  });

  it('keeps Add off until the form is valid, shows the first problem, and sends the request', async () => {
    const save = vi.spyOn(useBackupsStore.getState(), 'saveDestination').mockResolvedValue(null);
    const close = vi.fn();
    render(<DestinationDialog onClose={close} />);
    fireEvent.click(screen.getByRole('radio', { name: 'Azure Blob Storage' }));
    const add = screen.getByRole('button', { name: 'Add' });
    expect(add).toBeDisabled();
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Azure' } });
    fireEvent.change(screen.getByLabelText('Storage account'), { target: { value: 'MyAccount' } });
    expect(add).toBeDisabled();
    expect(screen.getByText(/storage account name has 3 to 24/)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('Storage account'), { target: { value: 'myhomebackup' } });
    fireEvent.change(screen.getByLabelText('Container'), { target: { value: 'yard-backup' } });
    fireEvent.change(screen.getByLabelText('Account key'), { target: { value: KEY } });
    expect(add).toBeEnabled();
    fireEvent.click(add);
    await vi.waitFor(() => expect(close).toHaveBeenCalled());
    expect(save).toHaveBeenCalledWith({ name: 'Azure', kind: 'azure', config: { account: 'myhomebackup', container: 'yard-backup', folder: '' }, credentials: { accountKey: KEY } }, undefined);
  });

  it('shows the server’s plain sentence when the test fails', async () => {
    vi.spyOn(useBackupsStore.getState(), 'saveDestination').mockResolvedValue('Azure did not accept the key or SAS token.');
    render(<DestinationDialog onClose={vi.fn()} />);
    fireEvent.click(screen.getByRole('radio', { name: 'Azure Blob Storage' }));
    fireEvent.change(screen.getByLabelText('Name'), { target: { value: 'Azure' } });
    fireEvent.change(screen.getByLabelText('Storage account'), { target: { value: 'myhomebackup' } });
    fireEvent.change(screen.getByLabelText('Container'), { target: { value: 'yard-backup' } });
    fireEvent.change(screen.getByLabelText('Account key'), { target: { value: KEY } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Azure did not accept the key or SAS token.');
  });

  it('a change never prefills the key, says it is saved, and fixes the kind', () => {
    render(<DestinationDialog destination={saved} onClose={vi.fn()} />);
    expect(screen.getByLabelText('Account key')).toHaveValue('');
    expect(screen.getByText('Saved. Leave empty to keep it.')).toBeInTheDocument();
    expect(screen.getByLabelText('Storage account')).toHaveValue('myhomebackup');
    expect(document.body.textContent).not.toContain(KEY);
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    // Switching to a SAS token is a new secret: nothing is saved of that kind.
    fireEvent.click(screen.getByRole('button', { name: 'SAS token' }));
    expect(screen.queryByText('Saved. Leave empty to keep it.')).toBeNull();
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  });

  it('shows the custom endpoint checkbox only for a suffix that is not Azure\'s, and sends the confirmation with it', () => {
    const first = render(<DestinationDialog destination={{ ...saved, config: { ...saved.config, endpointSuffix: 'core.chinacloudapi.cn' } }} onClose={vi.fn()} />);
    expect(screen.queryByRole('checkbox', { name: /Custom endpoint/ })).toBeNull();
    first.unmount();
    render(<DestinationDialog destination={{ ...saved, config: { ...saved.config, endpointSuffix: 'azure.example.org' } }} onClose={vi.fn()} />);
    expect(screen.getByRole('checkbox', { name: /Custom endpoint/ })).not.toBeChecked();
    const d = { ...filled(), endpointSuffix: 'azure.example.org', customEndpoint: true };
    expect(destinationInput(d, false).config).toEqual(expect.objectContaining({ endpointSuffix: 'azure.example.org', customEndpoint: true }));
    expect(destinationInput({ ...filled(), endpointSuffix: 'core.usgovcloudapi.net', customEndpoint: true }, false).config).not.toHaveProperty('customEndpoint');
  });

  it('opens "Other Azure cloud" on its own when a suffix is saved', () => {
    render(<DestinationDialog destination={{ ...saved, config: { ...saved.config, endpointSuffix: 'core.chinacloudapi.cn' } }} onClose={vi.fn()} />);
    expect(screen.getByText('Other Azure cloud').closest('details')).toHaveAttribute('open');
    expect(screen.getByLabelText('Endpoint suffix')).toHaveValue('core.chinacloudapi.cn');
  });
});
