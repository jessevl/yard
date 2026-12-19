/**
 * @file RecoveryKeyCard.tsx
 * @description The recovery key as a card beside the destinations: why it matters (cloud, Azure and SFTP backups cannot be read without it, and a new box needs it to restore Yard), whether the person said they saved it (a status word), and Show, which fetches it on demand (the server audits the view). While shown: Copy, "I saved it" and Hide. The key is never kept after Hide.
 * Used by: the Backups page.
 */
import { useState } from 'react';
import type { RecoveryKeyInfo } from '@/api';
import { Check, Copy, KeyRound } from '@/icons/chrome';
import { formatDateTime } from '@/lib/format';
import { useBackupsStore } from '@/stores/backupsStore';
import { useRecoveryKeyStore } from '@/stores/recoveryKeyStore';
import { CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { StatusWord } from '@frameer/components/ui/StatusWord';

export function RecoveryKeyCard({ info }: { info: RecoveryKeyInfo }) {
  const shown = useRecoveryKeyStore((s) => s.shown);
  const error = useRecoveryKeyStore((s) => s.error);
  const [copied, setCopied] = useState(false);
  const confirmedAt = shown?.confirmedAt ?? info.confirmedAt;
  const unsafe = !confirmedAt && info.cloudDestinations > 0;

  const copy = async () => {
    if (!shown) return;
    try {
      await navigator.clipboard.writeText(shown.key);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  const saved = async () => {
    if (await useRecoveryKeyStore.getState().confirm()) void useBackupsStore.getState().load();
  };

  return (
    <section aria-label="Recovery key" className="flex min-w-0 flex-col gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] p-4">
      <div className="flex items-start gap-3">
        <GlyphTile size={40}>
          <KeyRound className="h-5 w-5" />
        </GlyphTile>
        <div className="min-w-0 flex-1">
          <h3 className="text-[15px] font-[650] text-[var(--ink)]">Recovery key</h3>
          <p className="text-[12.5px] text-[var(--ink-2)]">{confirmedAt ? `Saved ${formatDateTime(confirmedAt)}` : 'Not saved yet'}</p>
        </div>
        <StatusWord tone={confirmedAt ? 'ok' : unsafe ? 'warn' : 'quiet'}>{confirmedAt ? 'Saved' : 'Not saved'}</StatusWord>
      </div>
      <p className="text-[13px] text-[var(--ink-2)]">
        {info.warning || 'Without the recovery key, backups kept in the cloud or on another server cannot be read, and a new box cannot restore Yard’s settings.'}
      </p>
      {unsafe ? (
        <p className="text-[12.5px]" style={{ color: 'var(--hue-orange-ink)' }}>
          You back up to {info.cloudDestinations} {info.cloudDestinations === 1 ? 'place' : 'places'} outside this box. If this server is lost, those copies are unreadable without the key.
        </p>
      ) : null}
      <ErrorLine message={error} />
      {shown ? (
        <div className="flex flex-col gap-2">
          <p
            aria-label="Recovery key"
            className="select-all break-all rounded-[var(--radius-tree)] border border-[var(--line)] bg-[var(--paper)] p-3 font-mono text-[13px] leading-6 text-[var(--ink)]"
            data-testid="recovery-key"
          >
            {shown.key}
          </p>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={OUTLINE_BUTTON} onClick={() => void copy()}>
              <Copy className="h-4 w-4" aria-hidden="true" />
              {copied ? 'Copied' : 'Copy'}
            </button>
            {confirmedAt ? null : (
              <button type="button" className={CORAL_BUTTON} onClick={() => void saved()}>
                <Check className="h-4 w-4" aria-hidden="true" />I saved it
              </button>
            )}
            <button
              type="button"
              className={OUTLINE_BUTTON}
              onClick={() => {
                setCopied(false);
                useRecoveryKeyStore.getState().hide();
              }}
            >
              Hide
            </button>
          </div>
        </div>
      ) : (
        <div>
          <button type="button" className={OUTLINE_BUTTON} onClick={() => void useRecoveryKeyStore.getState().show()}>
            Show recovery key
          </button>
        </div>
      )}
    </section>
  );
}
