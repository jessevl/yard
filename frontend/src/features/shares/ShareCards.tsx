/**
 * @file ShareCards.tsx
 * @description The shares as cards on a phone, where the table would scroll sideways: the name with its flags (Time Machine, Guests, recycle bin), the folder and size, who can open it with their names, and the two addresses with their copy buttons. The card opens the share; the menu is the table's.
 * Used by: SharesPage.
 */
import type { ReactNode } from 'react';
import type { Share, ShareFlag } from '@/api';
import { formatBytes } from '@/lib/format';
import { StatusChip } from '@/ui/StatusChip';
import type { Status } from '@/ui/status';
import { AddressLines } from '@/ui/AddressLines';
import { AvatarStack } from './Avatars';
import { accessSummary } from './shareForm';

interface Props {
  shares: readonly Share[];
  open: string | null;
  flagStatus: Record<ShareFlag, Status>;
  onOpen: (id: string) => void;
  menu: (share: Share) => ReactNode;
}

export function ShareCards({ shares, open, flagStatus, onOpen, menu }: Props) {
  return (
    <ul aria-label="Shares" className="m-0 flex list-none flex-col gap-3 p-0">
      {shares.map((share) => (
        <li key={share.id} data-testid={`share-${share.name}`} aria-current={share.id === open ? true : undefined} className={`flex flex-col gap-2.5 rounded-[var(--radius-list)] border p-3.5 ${share.id === open ? 'border-[var(--coral-line)] bg-[var(--coral-soft)]' : 'border-[var(--line)] bg-[var(--paper)]'}`}>
          <div className="flex items-start gap-2">
            <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
              <button type="button" onClick={() => onOpen(share.id)} className="min-h-8 max-w-full truncate rounded-sm text-left text-[15px] font-[600] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
                {share.name}
              </button>
              {share.flags.map((flag) => (
                <StatusChip key={flag} status={flagStatus[flag]} />
              ))}
            </span>
            {menu(share)}
          </div>
          <span className="text-[12.5px] text-[var(--ink-2)]">
            {share.folderName || '—'} · {share.sizeBytes === null ? 'Measuring…' : formatBytes(share.sizeBytes)}
            {share.timeMachine && share.tmQuotaGB > 0 ? ` of ${formatBytes(share.tmQuotaGB * 1e9)}` : ''}
          </span>
          <span className="flex min-w-0 items-center gap-2">
            <AvatarStack names={share.access.map((a) => a.linuxName)} summary={accessSummary(share)} empty={accessSummary(share)} />
            {share.access.length > 0 ? <span className="min-w-0 text-[12.5px] text-[var(--ink-2)]">{share.access.map((a) => a.linuxName).join(', ')}</span> : null}
          </span>
          {share.problem ? <span className="text-xs text-[var(--ink-2)]">{share.problem}</span> : <AddressLines name={share.name} windows={share.paths.windows} mac={share.paths.mac} />}
        </li>
      ))}
    </ul>
  );
}
