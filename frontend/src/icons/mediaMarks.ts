/**
 * @file mediaMarks.ts
 * @description The media apps' tiles: Frameer's glass card with one glyph in Drift's line in the app's hue and no sheets behind, so they read as guests beside the family marks. Built at runtime from Frameer's glass kit (`paletteOf`, `defs`, `glass`), never drawn by hand; the glyph paths are Yard's own, not the projects' logos. Every call takes a `key` that goes into the gradient ids, so two tiles of one app on a page never share (and never fight over) a `url(#…)`.
 * Used by: MediaMark, and through it the Pre-built rows, the media sheet and the app panel.
 */
import { defs, glass, rr, SHAPES } from '../../frameer/src/icons/glass.ts';
import { groupTransform } from '../../frameer/src/icons/draw.ts';
import { paletteOf } from '../../frameer/src/icons/palette.ts';

export const MEDIA_IDS = ['sabnzbd'] as const;
export type MediaId = (typeof MEDIA_IDS)[number];

export const isMediaId = (id: string): id is MediaId => (MEDIA_IDS as readonly string[]).includes(id);

/** Each app's hue (one of Drift's) and its glyph on the 24 grid. */
export const MEDIA_GLYPHS: Record<MediaId, { hue: string; paths: readonly string[] }> = {
  sabnzbd: { hue: '#8C857D', paths: [rr(4.5, 3.5, 15, 17, 2.5), 'M8.5 8.5h7M8.5 12h7M8.5 15.5h4'] },
};

/** The app's name as the screens say it. */
export const MEDIA_NAMES: Record<MediaId, string> = {
  sabnzbd: 'SABnzbd',
};

/** Ids go into an SVG `url(#…)`, so a key is cut down to letters, digits and underscores. */
const safe = (key: string) => key.replace(/[^A-Za-z0-9_]/g, '_');

/** The tile as an SVG string. `label` makes it an image with that name; without it the SVG is decorative. */
export function mediaTile(id: MediaId, size: number, key = '', label?: string): string {
  const { hue, paths } = MEDIA_GLYPHS[id];
  const c = paletteOf(hue);
  const p = `m_${id}_${size}_${safe(key)}_`;
  const small = size <= 32;
  const weight = small ? 2.6 : 2.3;
  const a11y = label ? `role="img" aria-label="${label.replace(/"/g, '&quot;')}"` : 'aria-hidden="true"';
  const glyph = `<g transform="translate(256 256) scale(11.2) translate(-12 -12)" fill="none" stroke="url(#${p}ink24)" stroke-width="${weight}" stroke-linecap="round" stroke-linejoin="round">${paths.map((d) => `<path d="${d}"/>`).join('')}</g>`;
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 512 512" fill="none" ${a11y}>${defs(p, c)}<g transform="${groupTransform(small)}" filter="url(#${p}shadow)">${glass(p, c, SHAPES.std)}${glyph}</g></svg>`;
}
