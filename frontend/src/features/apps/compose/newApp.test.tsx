/**
 * @file newApp.test.tsx
 * @description The New app flow with the editor replaced by a plain text area (CodeMirror needs a real browser layout): typing is analysed after a pause and shows "What Yard found"; Deploy stays off with the reason until the name, the file and every variable are fine; generating a secret satisfies a variable; Deploy sends the draft and shows the job; a failed job shows compose's message with the failing line and goes back to the file.
 */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Analysis, Job } from '@/api';
import { useComposeStore } from '@/stores/composeStore';
import { useJobsStore } from '@/stores/jobsStore';
import { ANALYZE_DELAY_MS } from './useAnalysis';
import { NewAppPage } from './NewAppPage';

const api = vi.hoisted(() => ({
  analyzeCompose: vi.fn(),
  createApp: vi.fn(),
  getJob: vi.fn(),
  cancelJob: vi.fn(),
  followJobLog: vi.fn(),
  subscribeTopic: vi.fn(() => () => undefined),
}));

vi.mock('@tanstack/react-router', async (importOriginal) => ({ ...(await importOriginal<typeof import('@tanstack/react-router')>()), useRouter: () => ({ history: { push: vi.fn() } }) }));
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api')>()), ...api }));
vi.mock('./LazyComposeEditor', () => ({
  LazyComposeEditor: (props: { value: string; label: string; onChange?: (v: string) => void; readOnly?: boolean; marks?: { line: number; message: string }[] }) => (
    <div>
      <textarea aria-label={props.label} value={props.value} readOnly={props.readOnly} onChange={(e) => props.onChange?.(e.target.value)} />
      {props.marks?.map((m) => (
        <span key={m.line} data-testid="mark">{`${m.line}: ${m.message}`}</span>
      ))}
    </div>
  ),
}));

function analysis(patch: Partial<Analysis> = {}): Analysis {
  return {
    valid: true,
    services: [
      { name: 'mealie', image: 'ghcr.io/mealie:latest', tag: 'latest', role: 'web', healthcheck: false, restart: '', line: 2 },
      { name: 'db', image: 'postgres:16', tag: '16', role: 'database', database: 'postgres', healthcheck: false, restart: '' },
    ],
    ports: [],
    webPort: { service: 'mealie', container: 9000, published: 9925, source: 'guess' },
    folders: [],
    volumes: ['db'],
    variables: [{ name: 'DB_PASSWORD', services: ['db'], status: 'missing', secret: true, generate: true }],
    warnings: [{ code: 'latest-tag', message: 'Line 4 uses latest. Pin a version.', line: 4 }],
    errors: [],
    ...patch,
  };
}

const failedJob: Job = { id: 'j1', kind: 'app.deploy', resource: 'app:mealie', status: 'failed', progress: 40, message: '', actor: '', error: 'services.web.prots is not a setting compose knows. (compose.yml, line 4)', created: '', started: '', finished: '' };

beforeEach(() => {
  vi.clearAllMocks();
  useComposeStore.getState().reset();
  useJobsStore.setState({ jobs: {}, actions: {} });
  api.analyzeCompose.mockResolvedValue({ compose: '', analysis: analysis() });
  api.followJobLog.mockReturnValue(() => undefined);
});

async function typeFile(text = 'services:\n  mealie:\n') {
  fireEvent.change(screen.getByLabelText('compose.yml'), { target: { value: text } });
  await waitFor(() => expect(api.analyzeCompose).toHaveBeenCalled(), { timeout: ANALYZE_DELAY_MS * 4 });
  await screen.findByTestId('service-mealie');
}

describe('NewAppPage', () => {
  it('is for one app or a compose file: the suite has its own page', () => {
    render(<NewAppPage />);
    expect(screen.queryByTestId('suite-section')).not.toBeInTheDocument();
  });

  it('analyses after a pause and shows what Yard found', async () => {
    render(<NewAppPage />);
    await typeFile();
    expect(screen.getByTestId('service-mealie')).toHaveTextContent('Web app · port 9000');
    expect(screen.getByTestId('service-db')).toHaveTextContent('PostgreSQL');
    expect(screen.getByRole('button', { name: 'Line 4' })).toBeInTheDocument();
    expect(screen.getByTestId('mark')).toHaveTextContent('4: Line 4 uses latest');
    // One request for the pause, not one per keystroke.
    expect(api.analyzeCompose).toHaveBeenCalledTimes(1);
  });

  it('keeps Deploy off with the reason until name and secret are done, then deploys', async () => {
    api.createApp.mockResolvedValue({ app: { slug: 'mealie' }, job: { id: 'j1' }, analysis: analysis(), generated: ['DB_PASSWORD'] });
    api.getJob.mockResolvedValue({ ...failedJob, status: 'running', error: '' });
    render(<NewAppPage />);
    await typeFile();
    const deploy = screen.getByRole('button', { name: 'Deploy' });
    expect(deploy).toBeDisabled();
    expect(screen.getByText('Give the app a name.')).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText('App name'), { target: { value: 'Mealie' } });
    expect(deploy).toBeDisabled();
    expect(screen.getByText('DB_PASSWORD needs a value.')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Generate' }));
    expect(screen.getByRole('button', { name: 'Generated' })).toHaveAttribute('aria-pressed', 'true');
    expect(deploy).toBeEnabled();

    fireEvent.click(deploy);
    await waitFor(() => expect(api.createApp).toHaveBeenCalled());
    expect(api.createApp.mock.calls[0]?.[0]).toMatchObject({ name: 'Mealie', env: [{ name: 'DB_PASSWORD', generate: true }] });
    expect(await screen.findByTestId('deploy-status')).toBeInTheDocument();
  });

  it('shows a failed job with compose’s line marked and returns to the file', async () => {
    api.createApp.mockResolvedValue({ app: { slug: 'mealie' }, job: { id: 'j1' }, analysis: analysis(), generated: [] });
    api.getJob.mockResolvedValue(failedJob);
    api.analyzeCompose.mockResolvedValue({ compose: '', analysis: analysis({ variables: [] }) });
    render(<NewAppPage />);
    await typeFile('services:\n  web:\n    prots: 1\n');
    fireEvent.change(screen.getByLabelText('App name'), { target: { value: 'Mealie' } });
    fireEvent.click(screen.getByRole('button', { name: 'Deploy' }));

    expect(await screen.findByText('Compose stopped at line 4 of compose.yml.')).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('services.web.prots is not a setting compose knows.');
    expect(screen.getByTestId('mark')).toHaveTextContent('4: services.web.prots');

    fireEvent.click(screen.getByRole('button', { name: 'Back to the file' }));
    expect(await screen.findByLabelText('compose.yml')).toBeInTheDocument();
  });

  it('sends the typed name so relative paths use the app’s own folder', async () => {
    render(<NewAppPage />);
    await typeFile();
    fireEvent.change(screen.getByLabelText('App name'), { target: { value: 'Mealie' } });
    await waitFor(() => expect(api.analyzeCompose).toHaveBeenCalledTimes(2), { timeout: ANALYZE_DELAY_MS * 4 });
    expect(api.analyzeCompose.mock.calls[1]?.[0]).toMatchObject({ name: 'Mealie' });
  });

  it('names a single container with the App name, so it can be analysed and deployed', async () => {
    render(<NewAppPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Single container' }));
    fireEvent.change(screen.getByLabelText('App name'), { target: { value: 'Mealie' } });
    fireEvent.change(screen.getByLabelText('Image'), { target: { value: 'ghcr.io/mealie-recipes/mealie:v2.1.0' } });
    await waitFor(() => expect(api.analyzeCompose).toHaveBeenCalled(), { timeout: ANALYZE_DELAY_MS * 4 });
    expect(api.analyzeCompose.mock.calls.at(-1)?.[0]).toMatchObject({ container: { name: 'Mealie', image: 'ghcr.io/mealie-recipes/mealie:v2.1.0' } });
  });

  it('starts from a blank file', async () => {
    render(<NewAppPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Start from a blank file' }));
    await act(async () => undefined);
    expect((screen.getByLabelText('compose.yml') as HTMLTextAreaElement).value).toContain('services:');
  });
});
