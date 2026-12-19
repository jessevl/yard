/**
 * @file mediaMarks.test.ts
 * @description The media tiles: every app has a glyph, sizes are honoured, and gradient ids are unique per instance.
 */
import { describe, expect, it } from 'vitest';
import { MEDIA_GLYPHS, MEDIA_IDS, MEDIA_NAMES, mediaTile } from './mediaMarks';

const idsOf = (svg: string) => [...svg.matchAll(/ id="([^"]+)"/g)].map((m) => m[1]);

describe('mediaTile', () => {
  it('has a glyph, a hue and a name for every media app', () => {
    for (const id of MEDIA_IDS) {
      expect(MEDIA_GLYPHS[id].paths.length).toBeGreaterThan(0);
      expect(MEDIA_GLYPHS[id].hue).toMatch(/^#[0-9A-F]{6}$/i);
      expect(MEDIA_NAMES[id]).not.toBe('');
      expect(mediaTile(id, 28)).toContain(MEDIA_GLYPHS[id].paths[0]);
    }
  });

  it('draws at the size asked for', () => {
    const svg = mediaTile('sabnzbd', 56);
    expect(svg).toContain('width="56" height="56"');
    expect(mediaTile('sabnzbd', 24)).toContain('width="24" height="24"');
  });

  it('gives each instance its own ids and every url() points at one of them', () => {
    const a = mediaTile('sabnzbd', 28, 'a');
    const b = mediaTile('sabnzbd', 28, 'b');
    const ids = idsOf(a);
    expect(ids.length).toBeGreaterThan(5);
    expect(new Set(ids).size).toBe(ids.length);
    expect(idsOf(b).filter((i) => ids.includes(i))).toEqual([]);
    for (const m of a.matchAll(/url\(#([^)]+)\)/g)) expect(ids).toContain(m[1]);
  });

  it('is an image with the app name when labelled and decoration otherwise', () => {
    expect(mediaTile('sabnzbd', 28, 'k', 'SABnzbd')).toContain('role="img" aria-label="SABnzbd"');
    expect(mediaTile('sabnzbd', 28, 'k')).toContain('aria-hidden="true"');
  });
});
