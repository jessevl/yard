/**
 * @file FilesAccess.tsx
 * @description A person's access to each share, one row per share with none, read, or read and write (the same choices as the Shares page). Used by the add form (what they open from the start) and by the person's panel (saved on change). Giving the first share makes the hidden account that opens it on Windows and macOS; the note says so in words.
 * Used by: AddPersonPanel and PersonPanel.
 */
import { useEffect } from 'react';
import type { ShareChoice } from '@/api';
import { useSharesStore } from '@/stores/sharesStore';
import { Segmented } from '@/ui/controls';
import { PanelNote, PanelSection } from '@/ui/Property';

const FILES_CHOICES: { value: ShareChoice; label: string }[] = [
  { value: 'none', label: 'None' },
  { value: 'read', label: 'Read' },
  { value: 'write', label: 'Read and write' },
];

export function FilesAccess({ who, value, onChange, disabled = false }: { who: string; value: Record<string, ShareChoice>; onChange: (shareId: string, level: ShareChoice) => void; disabled?: boolean }) {
  const shares = useSharesStore((s) => s.shares);
  const loaded = useSharesStore((s) => s.loaded);

  useEffect(() => {
    if (!useSharesStore.getState().loaded) void useSharesStore.getState().load();
  }, []);

  return (
    <PanelSection title="Files access">
      {loaded && shares.length === 0 ? (
        <PanelNote>There are no shares yet. Make one on the Shares page, then give {who} access here.</PanelNote>
      ) : (
        <>
          <PanelNote>The shares {who} can open from a computer. The first one sets up their share sign-in; it uses the same password as Yard.</PanelNote>
          {shares.map((share) => (
            <div key={share.id} className="flex flex-wrap items-center gap-2.5 rounded-[13px] border border-[var(--line)] bg-[var(--paper-2)] px-3 py-1.5">
              <span className="min-w-0 flex-[1_1_90px] truncate text-[13.5px] font-[550] text-[var(--ink)]">{share.name}</span>
              <Segmented fillOnPhone options={FILES_CHOICES} value={value[share.id] ?? 'none'} label={`Access to ${share.name}`} onChange={(level) => !disabled && onChange(share.id, level)} />
            </div>
          ))}
        </>
      )}
    </PanelSection>
  );
}
