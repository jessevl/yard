/**
 * @file SharesPage.tsx
 * @description The Shares screen: a table of shares (name with its Windows path, folder, who has access as stacked initials, size, flags), Samba's install and apply state as banners. A row opens the share in the side panel (?open=<id>, or ?open=new with ?folder=<id> from a folder's "Share this folder"); the row menu edits, copies the path or deletes. Shares are for the home network and the tailnet only, which the page says plainly.
 * Used by: the /storage/shares route.
 */
import { useNarrowWindow } from '@/lib/useNarrowWindow';
import { useEffect, useState } from 'react';
import { PanelContent } from '@frameer/shell/StageParts';
import { useSelectedRow } from '@/lib/useSelectedRow';
import { RowMenu } from '@/ui/RowMenu';
import { EmptyState } from '@frameer/components/ui/EmptyState';
import type { Share, ShareFlag } from '@/api';
import { Folder, Loader2 } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { useSharesStore } from '@/stores/sharesStore';
import { Banner, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine, Page, PageHeader } from '@/ui/Page';
import { StatusChip } from '@/ui/StatusChip';
import type { Status } from '@/ui/status';
import { Cell, Row, Table } from '@/ui/Table';
import { AddressLines } from '@/ui/AddressLines';
import { AvatarStack } from './Avatars';
import { ShareCards } from './ShareCards';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { DeleteShareDialog, ShareEditor } from './ShareEditor';
import { accessSummary, FLAG_LABEL } from './shareForm';

const FLAG_STATUS: Record<ShareFlag, Status> = {
  guests: { tone: 'warn', icon: 'alert', label: FLAG_LABEL.guests },
  recycle: { tone: 'neutral', icon: 'dot', label: FLAG_LABEL.recycle },
  timeMachine: { tone: 'info', icon: 'dot', label: FLAG_LABEL.timeMachine },
  hidden: { tone: 'neutral', icon: 'dot', label: FLAG_LABEL.hidden },
};

export function SharesPage() {
  const { shares, status, folders, loaded, error, warning, load } = useSharesStore();
  const { id: open, select, clear } = useSelectedRow();
  const { id: preFolder, clear: clearFolder } = useSelectedRow('folder');
  const [deleting, setDeleting] = useState<Share | null>(null);
  const mobile = useIsMobile();
  const close = () => {
    clear();
    clearFolder();
  };

  useEffect(() => {
    void load();
  }, [load]);

  // While Samba installs, ask again until it is done.
  const settingUp = status?.setup.state === 'settingUp';
  useEffect(() => {
    if (!settingUp) return;
    const timer = setInterval(() => void load(), 4000);
    return () => clearInterval(timer);
  }, [settingUp, load]);

  // With the sheet open on a narrow window the table drops its Folder column (the sheet names the folder), so nothing scrolls sideways.
  const narrow = useNarrowWindow(1280);
  const editing = open === 'new' ? 'new' : (shares.find((share) => share.id === open) ?? null);
  const tight = narrow && editing !== null;
  const canAdd = folders.length > 0;
  const menu = (share: Share) => (
    <RowMenu
      label={`${share.name} actions`}
      items={[
        { label: 'Edit', onSelect: () => select(share.id) },
        { label: 'Copy Windows path', onSelect: () => void navigator.clipboard?.writeText(share.paths.windows) },
        { label: 'Copy Mac address', onSelect: () => void navigator.clipboard?.writeText(share.paths.mac) },
        { label: 'Delete share…', danger: true, onSelect: () => setDeleting(share) },
      ]}
    />
  );
  return (
    <Page testId="shares-page">
      <PageHeader
        title="Shares"
        sub="Folders people open from their computers. Only your home network and tailnet can reach them."
        actions={
          <button type="button" onClick={() => select('new')} disabled={!canAdd} className={CORAL_BUTTON}>
            New share
          </button>
        }
      />
      <ErrorLine message={error} />
      {settingUp ? (
        <Banner tone="info" label="File sharing" icon={<Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />} title="Setting up file sharing">
          Yard is installing file sharing on this machine. Your shares start working when it is done.
        </Banner>
      ) : null}
      {status?.setup.state === 'failed' ? (
        <Banner tone="warn" label="File sharing" icon={<Folder className="h-4 w-4" aria-hidden="true" />} title="File sharing could not be set up" action={<ApplyButton />}>
          {status.setup.error || 'Installing file sharing failed.'} Yard tries again in a few minutes.
        </Banner>
      ) : null}
      {warning || status?.error ? (
        <Banner tone="warn" label="Saved with a warning" icon={<Folder className="h-4 w-4" aria-hidden="true" />} title="Saved, but file sharing was not updated" action={<ApplyButton />}>
          {warning || status?.error}
        </Banner>
      ) : null}
      {status?.discoveryError ? (
        <Banner tone="info" label="Finding the shares" icon={<Folder className="h-4 w-4" aria-hidden="true" />} title="Macs may not list the shares">
          {status.discoveryError} Typing the address still works.
        </Banner>
      ) : null}

      {!loaded ? (
        <p className="text-[13px] text-[var(--ink-2)]">Reading shares…</p>
      ) : shares.length === 0 ? (
        <div className="flex flex-col items-center py-8" data-testid="shares-empty">
          <EmptyState kind="shared" title={canAdd ? 'No shares yet' : 'Make a folder first'}>
            {canAdd ? 'A share opens a folder from Windows, Mac and Linux computers on your network. Add one to start.' : 'A share opens one of your folders, and you have none yet. Create a folder under Storage, then share it here.'}
          </EmptyState>
        </div>
      ) : mobile ? (
        <ShareCards shares={shares} open={open} flagStatus={FLAG_STATUS} onOpen={select} menu={menu} />
      ) : (
        <Table columns={tight ? 'minmax(200px,2.2fr) minmax(110px,1fr) 72px 40px' : 'minmax(200px,2.2fr) minmax(56px,0.6fr) minmax(110px,1fr) 72px 40px'} headers={tight ? ['Name', 'Who has access', 'Size', ''] : ['Name', 'Folder', 'Who has access', 'Size', '']} label="Shares" minWidth={tight ? 440 : 500} framed>
          {shares.map((share) => (
            <Row key={share.id} testId={`share-${share.name}`} selected={share.id === open} onOpen={() => select(share.id)}>
              <Cell>
                <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <button type="button" onClick={() => select(share.id)} className="max-w-full truncate rounded-sm text-left font-[550] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                    {share.name}
                  </button>
                  {share.flags.map((flag) => (
                    <StatusChip key={flag} status={FLAG_STATUS[flag]} />
                  ))}
                </span>
                {share.problem ? <span className="block text-xs text-[var(--ink-2)]">{share.problem}</span> : <AddressLines name={share.name} windows={share.paths.windows} mac={share.paths.mac} />}
              </Cell>
              {tight ? null : <Cell className="truncate text-[var(--ink-2)]">{share.folderName || '—'}</Cell>}
              <Cell>
                <span className="flex min-w-0 items-center gap-2">
                  <AvatarStack names={share.access.map((a) => a.linuxName)} summary={accessSummary(share)} empty={accessSummary(share)} />
                  {share.access.length > 0 ? <span className="min-w-0 text-xs text-[var(--ink-2)]">{share.access.map((a) => a.linuxName).join(', ')}</span> : null}
                </span>
              </Cell>
              <Cell className="tabular-nums text-[var(--ink-2)]">
                {share.sizeBytes === null ? 'Measuring…' : formatBytes(share.sizeBytes)}
                {share.timeMachine && share.tmQuotaGB > 0 ? <span className="block text-xs">of {formatBytes(share.tmQuotaGB * 1e9)}</span> : null}
              </Cell>
              <Cell>
                {menu(share)}
              </Cell>
            </Row>
          ))}
        </Table>
      )}
      {editing ? (
        <PanelContent title={editing === 'new' ? 'New share' : editing.name}>
          <ShareEditor key={editing === 'new' ? `new-${preFolder ?? ''}` : editing.id} share={editing === 'new' ? null : editing} initialFolder={preFolder ?? undefined} onClose={close} />
        </PanelContent>
      ) : null}
      {deleting ? <DeleteShareDialog share={deleting} onClose={() => setDeleting(null)} onDeleted={open === deleting.id ? close : undefined} /> : null}
    </Page>
  );
}

function ApplyButton() {
  const apply = useSharesStore((s) => s.apply);
  return (
    <button type="button" onClick={() => void apply()} className={OUTLINE_BUTTON}>
      Try again now
    </button>
  );
}
