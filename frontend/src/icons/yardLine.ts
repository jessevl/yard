/**
 * @file yardLine.ts
 * @description The one line drawing only Yard needs: `move` (app data or files moving between two disks), drawn with Frameer's line kit so it occludes, tints and lifts like the rest. Every other icon Yard shows is a drawing of Frameer's set, used by its own name: Overview `gauge`, Apps `allboards`, Storage `mydrive`, Backups `archive`, Network and Time and language `globe`, People `people`, Host `server`, Alerts `bell`, Resources `cpu`, Sign-in and security `shield`, Sessions `monitor`, Audit log `log`, Updates `upload`, Services `list`, Power `power`, Terminal `terminal`.
 * Each drawing exists once: a generic one belongs in Frameer's set, and registerLineIcons refuses a name the set already draws (a type error, and a throw when this file loads), so Yard can never replace a drawing Frameer's chrome shows.
 * They are registered when this file loads; icons/LineIcon.tsx imports it, so every LineIcon in Yard can draw them.
 * Used by: icons/LineIcon.tsx.
 */
import { registerLineIcons, type Draw } from '@frameer/icons/line.ts';

/** A solid currentColor shape, the darkest part of a drawing. */
const solid = (d: string) => `<path d="${d}" fill="currentColor"/>`;

export const YARD_LINE = {
  move: {
    name: 'Move',
    draw: (h) => h.g('M4.4 8h4.2a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H4.4a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2Z') + h.g('M15.4 8h4.2a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-4.2a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2Z') + `<g class="lift">${solid('M10.4 3h3.2a1 1 0 0 1 1 1v2.6a1 1 0 0 1-1 1h-3.2a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1Z')}</g>`,
  },
} satisfies Record<string, { name: string; draw: Draw }>;

registerLineIcons(YARD_LINE);

declare module '@frameer/icons/line' {
  // eslint-disable-next-line @typescript-eslint/no-empty-object-type
  interface ExtraLineNames extends Record<keyof typeof YARD_LINE, true> {}
}
