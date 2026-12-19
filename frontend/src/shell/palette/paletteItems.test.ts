/**
 * @file paletteItems.test.ts
 * @description The command palette's list: every page of every section is in it, every app, and the common actions; typing narrows it with the best label match first; nothing typed lists actions and pages only.
 */
import { describe, expect, it } from 'vitest';
import type { App } from '@/api';
import { PAGES, SECTIONS } from '../sections';
import { buildItems, filterItems } from './paletteItems';

const app = (name: string, slug = name.toLowerCase()) => ({ slug, name, image: `${slug}:1`, project: slug, managed: true, version: '1.0' }) as App;
const ITEMS = buildItems([app('Immich'), app('Jellyfin'), app('Paperless')]);
const labels = (q: string) => filterItems(ITEMS, q).map((i) => i.label);

describe('palette items', () => {
  it('has every page of every section', () => {
    const hrefs = new Set(ITEMS.map((i) => i.href));
    for (const section of SECTIONS) for (const id of section.pages) expect(hrefs.has(PAGES[id].to)).toBe(true);
  });
  it('has every app and the common actions', () => {
    expect(ITEMS.filter((i) => i.group === 'Apps').map((i) => i.href)).toEqual(['/apps/immich', '/apps/jellyfin', '/apps/paperless']);
    expect(labels('new app')).toContain('New app');
    expect(labels('new share')).toContain('New share');
    expect(labels('check for updates')).toContain('Check for updates…');
  });
  it('narrows as you type, best label first, and matches every word', () => {
    expect(labels('jelly')).toEqual(['Jellyfin']);
    expect(labels('app data')[0]).toBe('Docker storage');
    expect(labels('zzzz')).toEqual([]);
    expect(filterItems(ITEMS, '').some((i) => i.group === 'Apps')).toBe(false);
  });
  it('finds a page by the name its pane gives it', () => {
    expect(labels('disks')).toContain('Storage');
  });
});

describe('palette words', () => {
  it('finds Docker storage by the word volumes and opens New share on its form', () => {
    expect(labels('volumes')).toContain('Docker storage');
    expect(ITEMS.find((i) => i.label === 'New share')?.href).toBe('/storage/shares?open=new');
  });
});
