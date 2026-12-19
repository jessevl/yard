/**
 * @file CoverageBanner.tsx
 * @description What no enabled backup covers as an orange list: each place not backed up as a row (its glyph, name, the disk and size when the storage map knows them) with Skip, which remembers the choice, and "Add to a backup", which opens the backup editor with it chosen. Below it, "Skipped, by your choice" with Change, which asks again. The first four show and "Show N more" opens the rest. Quiet when everything is covered.
 * Used by: the Backups page.
 */
import { useState } from 'react';
import type { App, CoverageItem } from '@/api';
import { AlertTriangle, Folder, Square } from '@/icons/chrome';
import { useStorageMap } from '@/lib/useStorageMap';
import { useBackupsStore } from '@/stores/backupsStore';
import { placesNotBackedUp, uncoveredItems } from '@/lib/backupText';
import { formatBytes } from '@/lib/format';
import { Card } from '@/ui/Card';
import { AppIcon, OUTLINE_BUTTON } from '@/ui/controls';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { sourceFacts } from './backupViews';

function ItemGlyph({ item, apps }: { item: CoverageItem; apps: readonly App[] }) {
  const app = item.kind === 'app' ? apps.find((a) => a.slug === item.ref) : undefined;
  if (app?.icon) return <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" app={app} />;
  return (
    <GlyphTile size={30}>
      <Folder className="h-4 w-4" />
    </GlyphTile>
  );
}

/** How many places show before "Show N more", so a long list does not bury the backups. */
const FIRST = 4;

export function CoverageBanner({ items, apps = [], onAdd }: { items: readonly CoverageItem[]; apps?: readonly App[]; onAdd: (apps: string[], folders: string[]) => void }) {
  const { map } = useStorageMap();
  const [all, setAll] = useState(false);
  const open = uncoveredItems(items);
  const shown = all ? open : open.slice(0, FIRST);
  const skipped = items.filter((i) => !i.covered && i.ignored);
  if (open.length === 0 && skipped.length === 0) return null;
  const ignore = useBackupsStore.getState().ignore;
  const TEXT_BUTTON =
    'inline-flex h-8 items-center rounded-full px-3 text-[13px] font-medium text-[var(--ink)] hover:bg-black/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';
  return (
    <div className="flex flex-col gap-3">
      {open.length > 0 ? (
        <section aria-label="Not backed up" className="flex flex-col rounded-[var(--radius-list)] px-[18px] py-3.5" style={{ background: 'var(--hue-orange-fill)', color: 'var(--ink)' }}>
          <h3 className="flex items-center gap-2.5 pb-2.5 text-[14px] font-semibold" style={{ color: 'var(--hue-orange-ink)' }}>
            <AlertTriangle className="h-4 w-4 flex-shrink-0" aria-hidden="true" />
            {placesNotBackedUp(open.length)}
          </h3>
          <ul className="m-0 flex list-none flex-col p-0">
            {shown.map((item) => {
              const facts = sourceFacts(map, item.kind, item.ref);
              return (
                <li
                  key={`${item.kind}:${item.ref}`}
                  className="flex flex-wrap items-center gap-x-3 gap-y-2 border-t py-2.5 text-[13.5px]"
                  style={{ borderColor: 'color-mix(in srgb, var(--hue-orange-ink) 18%, transparent)' }}
                >
                  <ItemGlyph item={item} apps={apps} />
                  <span className="min-w-0 flex-1 truncate">
                    <b className="font-semibold">{item.name}</b>
                    {facts.disk || facts.bytes !== null ? (
                      <span className="text-[var(--ink-2)]"> · {[facts.disk, facts.bytes !== null ? formatBytes(facts.bytes) : null].filter(Boolean).join(' · ')}</span>
                    ) : null}
                  </span>
                  <button type="button" className={TEXT_BUTTON} aria-label={`Skip ${item.name}`} onClick={() => void ignore(item.kind, item.ref, true)}>
                    Skip
                  </button>
                  <button type="button" className={OUTLINE_BUTTON} aria-label={`Add ${item.name} to a backup`} onClick={() => (item.kind === 'app' ? onAdd([item.ref], []) : onAdd([], [item.ref]))}>
                    Add to a backup
                  </button>
                </li>
              );
            })}
          </ul>
          {open.length > FIRST ? (
            <button
              type="button"
              aria-expanded={all}
              onClick={() => setAll(!all)}
              className="mt-1 inline-flex h-8 items-center self-start rounded-full px-3 text-[13px] font-medium text-[var(--ink)] hover:bg-black/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            >
              {all ? 'Show fewer' : `Show ${open.length - FIRST} more`}
            </button>
          ) : null}
        </section>
      ) : null}
      {skipped.length > 0 ? (
        <Card label="Skipped, by your choice" className="gap-1">
          <h3 className="flex items-center gap-2 text-[14px] font-semibold text-[var(--ink)]">
            <Square className="h-4 w-4 flex-shrink-0 text-[var(--ink-2)]" aria-hidden="true" />
            Skipped, by your choice
          </h3>
          <ul className="m-0 flex list-none flex-col p-0">
            {skipped.map((item, index) => (
              <li key={`${item.kind}:${item.ref}`} className={`flex flex-wrap items-center gap-3 py-2 text-[13.5px] text-[var(--ink)] ${index ? 'border-t border-[var(--line)]' : ''}`}>
                <ItemGlyph item={item} apps={apps} />
                <span className="min-w-0 flex-1 truncate">{item.name}</span>
                <button type="button" className={OUTLINE_BUTTON} aria-label={`Change ${item.name}, ask me again`} onClick={() => void ignore(item.kind, item.ref, false)}>
                  Change
                </button>
              </li>
            ))}
          </ul>
        </Card>
      ) : null}
    </div>
  );
}
