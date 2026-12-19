/**
 * @file JobPicker.tsx
 * @description The picker under "What" in New backup: the shares, Yard folders and apps that are not chosen yet (an app's own files folder is not offered on its own: it comes with the app, whose row names it and counts its size), each a row with its size and disk (and "Not backed up" when no backup covers it), one click adds it. Experts add any other folder by its full path in a disclosure. Yard's own settings are a row too.
 * Used by: JobWhatStep.
 */
import type { App, Coverage, StorageMap } from '@/api';
import { Database, Folder, Plus, Shield } from '@/icons/chrome';
import { formatBytes } from '@/lib/format';
import { AppIcon } from '@/ui/controls';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { backupChip } from '@/lib/storageMapText';
import { StatusChip } from '@/ui/StatusChip';
import { sourceFacts } from './backupViews';
import { appFoldersOf, ownedFolderPaths } from './appFolders';
import { foldersOf, type JobDraft } from './jobForm';
import { folderChoices } from './pickerChoices';

interface Props {
  draft: JobDraft;
  apps: readonly App[];
  map: StorageMap | null;
  coverage: Coverage | null;
  onApp: (slug: string, on: boolean) => void;
  onFolders: (text: string) => void;
  onSettings: (on: boolean) => void;
}

const ROW =
  'flex min-h-11 w-full min-w-0 items-center gap-3 border-t border-[var(--line)] px-3.5 py-2 text-left first:border-t-0 hover:bg-[var(--hover)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

function PickRow({ icon, name, line, size, status, label, onClick }: { icon: React.ReactNode; name: string; line: string; size: string; status?: 'uncovered' | null; label: string; onClick: () => void }) {
  const chip = status ? backupChip(status) : null;
  return (
    <li>
      <button type="button" className={ROW} aria-label={label} onClick={onClick}>
        {icon}
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13.5px] font-[650] text-[var(--ink)]">{name}</span>
          <span className="block truncate text-xs text-[var(--ink-2)]">{line}</span>
        </span>
        {chip ? (
          <>
            <span className="hidden sm:inline-flex">
              <StatusChip status={chip} />
            </span>
            <span className="inline-flex sm:hidden">
              <StatusChip status={chip} iconOnly />
            </span>
          </>
        ) : null}
        <span className="min-w-[48px] text-right text-[12.5px] tabular-nums text-[var(--ink-2)]">{size}</span>
        <Plus className="h-4 w-4 flex-shrink-0 text-[var(--coral-ink)]" aria-hidden="true" />
      </button>
    </li>
  );
}

function Group({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section aria-label={title} className="flex flex-col gap-1.5">
      <h4 className="px-1 text-[12.5px] font-medium text-[var(--ink-2)]">{title}</h4>
      <ul className="m-0 flex list-none flex-col overflow-hidden rounded-2xl border border-[var(--line)] bg-[var(--paper)] p-0">{children}</ul>
    </section>
  );
}

const tile = (icon: React.ReactNode) => <GlyphTile size={30}>{icon}</GlyphTile>;

export function JobPicker({ draft, apps, map, coverage, onApp, onFolders, onSettings }: Props) {
  const chosen = new Set(foldersOf(draft.folders));
  const addFolder = (path: string) => onFolders([...chosen, path].join('\n'));
  const owned = ownedFolderPaths(coverage);
  const choices = folderChoices(map).filter((c) => !chosen.has(c.path) && !owned.has(c.path));
  const shares = choices.filter((c) => c.kind === 'share');
  const folders = choices.filter((c) => c.kind === 'folder');
  const others = apps.filter((a) => !(a.slug in draft.apps));
  const sizeOf = (bytes: number | null, measuring: boolean) => (bytes !== null ? formatBytes(bytes) : measuring ? 'Measuring…' : '');
  const folderRow = (c: (typeof choices)[number]) => (
    <PickRow
      key={c.path}
      icon={tile(<Folder className="h-4 w-4" />)}
      name={c.name}
      line={`On ${c.disk}`}
      size={sizeOf(c.bytes, c.measuring)}
      status={c.backup === 'uncovered' ? 'uncovered' : null}
      label={`Add ${c.name}`}
      onClick={() => addFolder(c.path)}
    />
  );
  return (
    <div className="flex flex-col gap-3 rounded-2xl bg-[var(--paper-2)] p-3.5" data-testid="job-picker">
      {shares.length > 0 ? <Group title="Shares">{shares.map(folderRow)}</Group> : null}
      {folders.length > 0 ? <Group title="Folders">{folders.map(folderRow)}</Group> : null}
      {others.length > 0 ? (
        <Group title="Apps">
          {others.map((app) => {
            const files = appFoldersOf(coverage, app.slug).files;
            // The app's own files come along by default, so its size includes them.
            const parts = [sourceFacts(map, 'app', app.slug).bytes, ...files.map((f) => sourceFacts(map, 'folder', f.path).bytes)];
            const bytes = parts.every((b) => b !== null) ? parts.reduce<number>((sum, b) => sum + (b ?? 0), 0) : null;
            return (
              <PickRow
                key={app.slug}
                icon={app.icon ? <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" app={app} /> : tile(<Database className="h-4 w-4" />)}
                name={app.name}
                line={files.length > 0 ? `App data, settings and ${files.map((f) => f.name).join(', ')}` : 'App data and settings'}
                size={bytes !== null ? formatBytes(bytes) : ''}
                label={`Add ${app.name}`}
                onClick={() => onApp(app.slug, true)}
              />
            );
          })}
        </Group>
      ) : null}
      {draft.settings ? null : (
        <Group title="Yard">
          <PickRow icon={tile(<Shield className="h-4 w-4" />)} name="Yard’s own settings" line="Database, compose files, people" size="" label="Add Yard’s own settings" onClick={() => onSettings(true)} />
        </Group>
      )}
      {shares.length + folders.length + others.length === 0 ? <p className="text-[13px] text-[var(--ink-2)]">Everything Yard knows about is chosen.</p> : null}
      <details className="text-[13px]">
        <summary className="cursor-pointer rounded-md py-1 font-medium text-[var(--ink-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">Another folder, by its path (advanced)</summary>
        <label className="mt-2 flex flex-col gap-1 text-[12.5px] font-medium text-[var(--ink-2)]">
          One full path per line
          <textarea
            value={draft.folders}
            onChange={(e) => onFolders(e.target.value)}
            rows={3}
            spellCheck={false}
            placeholder="/mnt/data/family"
            className="w-full min-w-0 rounded-[var(--radius-tree)] border border-[var(--line-2)] bg-[var(--paper)] p-3 font-mono text-[12.5px] text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
          />
        </label>
      </details>
    </div>
  );
}
