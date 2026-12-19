/**
 * @file paletteItems.ts
 * @description What the command palette can jump to or do: every page of every section (from `sections.ts`, so a new page is in the palette the day it is in the pane), every app Docker shows, and the common actions (New app, Pre-built apps, New share, Check for updates, the shortcuts sheet). Pure functions: `buildItems` lists them and `filterItems` ranks them for what was typed, so the choice and the order are tested without the screen.
 * Used by: CommandPalette.
 */
import type { App } from '@/api';
import { PAGES, SECTIONS, getSection } from '../sections';

export type PaletteGroup = 'Actions' | 'Pages' | 'Apps';

export interface PaletteItem {
  id: string;
  label: string;
  /** Where it lives, said quietly after the label ("Storage"). */
  hint?: string;
  group: PaletteGroup;
  /** Extra words the search also matches. */
  words?: string;
  /** A path to go to; an action has `run` instead. */
  href?: string;
  run?: 'check-updates' | 'shortcuts';
  /** An app item draws the app's picture before its name. */
  app?: App;
}

/** Words people type that the labels do not say (the UI's words rule keeps "volumes" and "journal" out of the labels). */
const ALIASES: Partial<Record<string, string>> = { volumes: 'volumes docker app data', hostlogs: 'journal syslog', security: 'password 2fa totp', time: 'timezone ntp', hardware: 'sensors temperature gpu', network: 'routes domains', host: 'yard version upgrade apt docker release' };

const ACTIONS: readonly PaletteItem[] = [
  { id: 'a.new-app', label: 'New app', hint: 'Deploy from a compose file', group: 'Actions', words: 'add create deploy compose', href: '/apps/new' },
  { id: 'a.prebuilt', label: 'Pre-built apps', hint: 'Install from the list', group: 'Actions', words: 'add install catalogue', href: '/apps/prebuilt' },
  { id: 'a.check', label: 'Check for updates…', hint: 'Ask the registries now', group: 'Actions', words: 'refresh newer images', run: 'check-updates' },
  { id: 'a.new-share', label: 'New share', hint: 'Open a folder to the network', group: 'Actions', words: 'smb samba add create folder', href: '/storage/shares?open=new' },
  { id: 'a.keys', label: 'Keyboard shortcuts', hint: '?', group: 'Actions', words: 'keys help', run: 'shortcuts' },
];

/** Every page of every section, named with its section. */
function pageItems(): PaletteItem[] {
  const items: PaletteItem[] = [];
  const seen = new Set<string>();
  for (const section of SECTIONS) {
    for (const id of section.pages) {
      const page = PAGES[id];
      if (seen.has(page.to)) continue;
      seen.add(page.to);
      const own = page.to === section.to;
      items.push({ id: `p.${id}`, label: own ? section.label : page.label, hint: own ? undefined : getSection(section.id).label, group: 'Pages', words: `${page.paneLabel ?? ''} ${ALIASES[id] ?? ''}`, href: page.to });
    }
  }
  return items;
}

export function buildItems(apps: readonly App[]): PaletteItem[] {
  const appItems = apps.map((app): PaletteItem => ({ id: `app.${app.slug}`, label: app.name, hint: app.managed ? app.version || app.image : 'Not started by Yard', group: 'Apps', words: `${app.slug} ${app.image} ${app.project ?? ''}`, href: `/apps/${app.slug}`, app }));
  return [...ACTIONS, ...pageItems(), ...appItems];
}

const RANK: Record<PaletteGroup, number> = { Actions: 0, Pages: 1, Apps: 2 };

/** The items that contain every word typed, best first: label starts with it, label contains it, then the rest (hint and words), each in list order. Nothing typed lists the actions and pages. */
export function filterItems(items: readonly PaletteItem[], query: string, limit = 40): PaletteItem[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (words.length === 0) return items.filter((i) => i.group !== 'Apps').slice(0, limit);
  const scored: { item: PaletteItem; score: number; at: number }[] = [];
  items.forEach((item, at) => {
    const label = item.label.toLowerCase();
    const hay = `${label} ${(item.hint ?? '').toLowerCase()} ${(item.words ?? '').toLowerCase()}`;
    if (!words.every((w) => hay.includes(w))) return;
    const score = label.startsWith(words[0] ?? '') ? 0 : words.every((w) => label.includes(w)) ? 1 : 2;
    scored.push({ item, score, at });
  });
  scored.sort((a, b) => a.score - b.score || RANK[a.item.group] - RANK[b.item.group] || a.at - b.at);
  return scored.slice(0, limit).map((s) => s.item);
}
