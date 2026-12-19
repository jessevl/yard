/**
 * @file YardTile.tsx
 * @description Yard's own update as a group of Frameer's settings kit on the Updates page: Up to date or Update ready (a state row), the running and the latest version, the last outcome (updated, rolled back or failed), and a line when Yard cannot check or cannot update itself. "Update to …" asks first; the Latest row shows the release notes, the outcome's Steps its steps, and the GitHub token row sets the token a private repository needs (kept sealed on the server, never shown again). The update replaces Yard's container, so the group keeps polling and says Yard is restarting until it answers, then reads the outcome. The page's Check now checks Yard too.
 * Used by: the Host updates page.
 */
import { useEffect, useState, type ReactNode } from 'react';
import type { YardOutcome, YardStatus } from '@/api';
import { AlertTriangle, ExternalLink, Loader2 } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { Group, Row, StatusRow } from '@frameer/settings';
import type { StatusTone } from '@frameer/components/ui/StatusWord';
import { useYardUpdateStore } from '@/stores/yardUpdateStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { TextField } from '@/ui/fields';
import { StatusChip } from '@/ui/StatusChip';
import type { Status } from '@/ui/status';
import { HostJobDialog } from './HostJobDialog';

const OUTCOME: Record<YardOutcome['status'], Status> = {
  succeeded: { tone: 'ok', icon: 'check', label: 'Updated' },
  rolled_back: { tone: 'warn', icon: 'restart', label: 'Rolled back' },
  failed: { tone: 'bad', icon: 'x', label: 'Failed' },
};

const TEXT_BUTTON = 'self-start rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

function Warn({ children }: { children: ReactNode }) {
  return (
    <p role="status" className="flex items-start gap-1.5 text-[12.5px] text-[var(--ink)]">
      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 flex-shrink-0" style={{ color: 'var(--hue-orange-ink)' }} aria-hidden="true" />
      <span>{children}</span>
    </p>
  );
}

function TokenDialog({ status, onClose }: { status: YardStatus; onClose: () => void }) {
  const { saveToken, clearToken } = useYardUpdateStore();
  const [token, setToken] = useState('');
  const needs = status.check.state === 'cant_check' && status.check.reason === 'needs_token';
  const save = () => {
    if (token.trim()) void saveToken(token.trim()).then((ok) => ok && onClose());
  };
  return (
    <Dialog
      title="GitHub access token"
      onClose={onClose}
      footer={
        <>
          {status.tokenSet ? (
            <button type="button" className={`${OUTLINE_BUTTON} mr-auto`} onClick={() => void clearToken().then(onClose)}>
              Remove token
            </button>
          ) : null}
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button type="submit" form="yard-token" className={CORAL_BUTTON} disabled={!token.trim()}>
            Save token
          </button>
        </>
      }
    >
      <form
        id="yard-token"
        className="flex flex-col gap-2.5 pb-2 pt-1"
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
      >
        <p className="text-[13px] text-[var(--ink-2)]">
          {needs ? 'Yard’s releases are in a private repository, so Yard needs a token to look for a new version.' : 'Yard’s releases are public, so you only need this for a private fork of Yard.'} Make a classic token (it starts with ghp_) with the repo and read:packages scopes: one token reads the release and pulls the image. A fine-grained token (github_pat_…) is refused by ghcr.io for packages. It is stored sealed and never shown again.
        </p>
        <TextField label="Token" type="password" autoComplete="off" spellCheck={false} value={token} onChange={(e) => setToken(e.target.value)} placeholder={status.tokenSet ? 'Saved. Paste a new one to replace it.' : ''} data-autofocus />
        {token.trim().startsWith('github_pat_') ? (
          <p role="status" className="text-[12.5px] text-[var(--ink-2)]">This is a fine-grained token. It can read the release, but ghcr.io refuses it for the image, so the update would fail at the pull. Use a classic token (ghp_…) with repo and read:packages.</p>
        ) : null}
      </form>
    </Dialog>
  );
}

function NotesDialog({ latest, onClose }: { latest: NonNullable<YardStatus['check']['latest']>; onClose: () => void }) {
  return (
    <Dialog
      title={`What’s new in ${latest.version}`}
      onClose={onClose}
      footer={
        <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
          Close
        </button>
      }
    >
      <div className="flex flex-col gap-2.5 pb-2 pt-1">
        {latest.publishedAt ? <p className="text-[12.5px] text-[var(--ink-2)]">Released {formatDateTime(latest.publishedAt)}</p> : null}
        <pre className="max-h-[50vh] overflow-auto whitespace-pre-wrap break-words font-sans text-[13px] text-[var(--ink)]" aria-label="Release notes">
          {latest.notes || 'No release notes.'}
        </pre>
        {latest.url ? (
          <a href={latest.url} target="_blank" rel="noreferrer" className={`inline-flex items-center gap-1.5 ${TEXT_BUTTON}`}>
            Release page
            <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
          </a>
        ) : null}
      </div>
    </Dialog>
  );
}

function UpdateDialog({ version, onClose, onUpdate }: { version: string; onClose: () => void; onUpdate: () => void }) {
  return (
    <Dialog
      title={`Update Yard to ${version}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose} data-autofocus>
            Cancel
          </button>
          <button type="button" className={CORAL_BUTTON} onClick={onUpdate}>
            Update now
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-2 pb-2 pt-1 text-[13.5px] text-[var(--ink)]">
        <p>Yard downloads the new version, replaces its own container and waits for it to answer. This page is unreachable for a minute or two.</p>
        <p className="text-[12.5px] text-[var(--ink-2)]">If the new version does not become healthy, the old one is put back. Your apps keep running.</p>
      </div>
    </Dialog>
  );
}

function Outcome({ outcome }: { outcome: YardOutcome }) {
  return (
    <div className="flex flex-col gap-1.5" data-testid="yard-outcome">
      <div className="flex flex-wrap items-center gap-2 text-[12.5px] text-[var(--ink-2)]">
        <StatusChip status={OUTCOME[outcome.status]} />
        <span>
          {outcome.fromVersion} → {outcome.toVersion}, {formatDateTime(outcome.finishedAt)}
        </span>
      </div>
      {outcome.message ? <p className="text-[12.5px] text-[var(--ink)]">{outcome.message}</p> : null}
      {outcome.steps.length > 0 ? (
        <details className="text-[12.5px] text-[var(--ink-2)]">
          <summary className="cursor-pointer rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">Steps</summary>
          <ol className="mt-1.5 flex flex-col gap-0.5 font-mono text-xs">
            {outcome.steps.map((step, i) => (
              <li key={i}>{step.text}</li>
            ))}
          </ol>
        </details>
      ) : null}
    </div>
  );
}

export function YardTile() {
  const { status, error, actionError, updating, offline, jobId, update } = useYardUpdateStore();
  const [dialog, setDialog] = useState<'update' | 'notes' | 'token' | null>(null);
  const [showLog, setShowLog] = useState(true);

  useEffect(() => {
    void useYardUpdateStore.getState().load();
  }, []);
  useEffect(() => {
    if (!updating && !offline) return;
    const timer = setInterval(() => void useYardUpdateStore.getState().load(), 3000);
    return () => clearInterval(timer);
  }, [updating, offline]);

  if (!status) {
    return (
      <Group title="Yard" testId="yard-tile">
        <Row line="upload" label="Yard" hint={error ?? (offline ? 'Yard is not answering. Trying again…' : 'Reading the version…')} />
      </Group>
    );
  }

  const latest = status.check.latest;
  const cant = status.check.state === 'cant_check';
  const needsToken = cant && status.check.reason === 'needs_token';
  const ready = status.updateAvailable && latest;
  const headline = updating || offline ? 'Updating' : ready ? 'Update ready' : needsToken ? 'Needs a token' : cant ? 'Could not check' : status.check.state === 'never' ? 'Not checked yet' : 'Up to date';
  const tone: StatusTone = ready ? 'warn' : cant ? 'bad' : updating || offline || status.check.state === 'never' ? 'quiet' : 'ok';

  return (
    <Group title="Yard" testId="yard-tile">
      <StatusRow line="upload" label="Yard" hint={<span className="font-mono text-xs">{status.version}</span>} tone={tone} status={headline} testId="yard-state" />
      {latest ? <Row line="sparkle" label="Latest" hint="What’s new" value={<span className="font-mono text-xs">{latest.version}</span>} onClick={() => setDialog('notes')} testId="yard-latest" /> : null}
      {status.check.checkedAt ? <Row line="timer" label="Checked" value={formatDateTime(status.check.checkedAt)} /> : null}
      {actionError || offline || updating || (!status.canUpdate && status.cannotUpdateReason) || cant || (!cant && status.check.note) || (!cant && status.check.state === 'ok' && !status.currentIsRelease) || (status.lastOutcome && !updating) ? (
        <div className="flex flex-col gap-2 px-3.5 py-3 max-sm:px-3">
          {actionError ? (
            <p role="alert" className="text-[12.5px]" style={{ color: 'var(--hue-red-ink)' }}>
              {actionError}
            </p>
          ) : null}
          {offline ? (
            <p role="status" className="flex items-center gap-2 text-[12.5px] text-[var(--ink)]">
              <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
              Yard is restarting into the new version. This page reconnects by itself.
            </p>
          ) : updating ? (
            <p role="status" className="text-[12.5px] text-[var(--ink)]">
              An update is running.{' '}
              {jobId && !showLog ? (
                <button type="button" className={TEXT_BUTTON} onClick={() => setShowLog(true)}>
                  Show the log
                </button>
              ) : null}
            </p>
          ) : null}
          {!status.canUpdate && status.cannotUpdateReason ? <Warn>Yard cannot update itself here. {status.cannotUpdateReason}</Warn> : null}
          {needsToken ? <Warn>Yard’s releases are private: add a GitHub token to look for a new version.</Warn> : null}
          {cant && !needsToken ? <Warn>Yard could not check for a new version. {status.check.message || 'Try again later.'}</Warn> : null}
          {!cant && status.check.note ? <Warn>Yard found a new version but cannot reach its image. {status.check.note}</Warn> : null}
          {!cant && status.check.state === 'ok' && !status.currentIsRelease ? <span className="text-[12.5px] text-[var(--ink-2)]">A development build, so Yard does not say it is out of date.</span> : null}
          {status.lastOutcome && !updating ? <Outcome outcome={status.lastOutcome} /> : null}
        </div>
      ) : null}
      {ready ? (
        <Row
          line="download"
          label={`Update to ${latest.version}`}
          hint={status.canUpdate ? 'Yard replaces its own container; your apps keep running.' : 'Yard cannot update itself here.'}
          control={
            <button type="button" className={CORAL_BUTTON} disabled={!status.canUpdate || updating} onClick={() => setDialog('update')}>
              Update to {latest.version}…
            </button>
          }
        />
      ) : null}
      <Row line="key" label="GitHub token" hint="Only for a private fork of Yard." value={status.tokenSet ? 'Set' : 'Not set'} onClick={() => setDialog('token')} name="GitHub token…" testId="yard-token" />

      {dialog === 'notes' && latest ? <NotesDialog latest={latest} onClose={() => setDialog(null)} /> : null}
      {dialog === 'token' ? <TokenDialog status={status} onClose={() => setDialog(null)} /> : null}
      {dialog === 'update' && latest ? (
        <UpdateDialog
          version={latest.version}
          onClose={() => setDialog(null)}
          onUpdate={() => {
            setDialog(null);
            setShowLog(true);
            void update();
          }}
        />
      ) : null}
      {jobId && showLog && (updating || offline) ? <HostJobDialog run={{ kind: 'yard', jobId }} offline={offline} onClose={() => setShowLog(false)} /> : null}
    </Group>
  );
}
