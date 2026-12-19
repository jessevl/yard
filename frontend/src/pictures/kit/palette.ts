/**
 * @file palette.ts
 * @description What a Yard picture is coloured with: Frameer's clay palette plus the ten hues (Frameer's clay hues: fill, stroke, a calm "mid" for objects, a soft tint), the three status strokes and the lamp light, all read from tokens so the pictures follow light and dark mode. Also how an app picks its colour (Drift keeps its coral, pulled toward the greys; every other app takes its icon hue).
 * Used by: every picture in src/pictures.
 */
import type { ClayPalette } from '@frameer/clay/clay';
import { clayHuesFrom, type ClayHue } from '@frameer/clay/clayHue';
import { longHex, mix } from '@frameer/icons/palette';
import { HUE_NAMES, type HueName } from '@frameer/lib/hues';

export interface YardPalette extends ClayPalette {
  /** The ten hues as a picture colours them (Frameer's `clayHuesFrom`, from the `--hue-*` tokens). */
  hue: Record<HueName, ClayHue>;
  /** Status lights: the green, orange and red strokes. */
  ok: string;
  warn: string;
  bad: string;
  /** Lamp light, for a light that is on or something in progress. */
  lit: string;
}

/** A Yard palette from a token lookup (pure; `yardPalette` is the cached one for the app). */
export function yardPaletteFrom(readToken: (name: string) => string, pal: ClayPalette): YardPalette {
  // In full #RRGGBB: a minified stylesheet may shorten a token (#FFFFFF to #fff), and the mixing is hex-only.
  const hue = clayHuesFrom((name) => longHex(readToken(name)), pal);
  return { ...pal, hue, ok: hue.green.stroke, warn: hue.orange.stroke, bad: hue.red.stroke, lit: `rgb(${pal.warm})` };
}

const cache = new Map<string, YardPalette>();

/** The Yard palette for a clay palette, read once per theme from the document's computed tokens. */
export function yardPalette(pal: ClayPalette): YardPalette {
  const key = `${pal.dark}|${pal.g[0]}|${pal.coral}`;
  const known = cache.get(key);
  // The sun changes with the hour, the colours do not: keep the cached colours and take the frame's sun.
  if (known) return pal.sun === known.sun ? known : { ...known, sun: pal.sun };
  const style = getComputedStyle(document.documentElement);
  const made = yardPaletteFrom((name) => style.getPropertyValue(name).trim(), pal);
  cache.set(key, made);
  return made;
}

/** Drops the cache (tests; tokens changed). */
export function forgetYardPalette(): void {
  cache.clear();
}

/** "r,g,b" of a `#RRGGBB` colour, for glows; `fallback` when the colour is not a hex. */
export function rgbOf(colour: string, fallback: string): string {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(colour);
  if (!m) return fallback;
  return `${parseInt(m[1] ?? '0', 16)},${parseInt(m[2] ?? '0', 16)},${parseInt(m[3] ?? '0', 16)}`;
}

/** An app's picture colour: one of the ten hues, or Drift's own coral. */
export type ColourKey = HueName | 'drift';

export function colourKeyOf(app: { slug: string; image: string; icon: { hue: string } }): ColourKey {
  if (app.slug === 'drift' || app.image.includes('jessevl/drift')) return 'drift';
  return (HUE_NAMES as readonly string[]).includes(app.icon.hue) ? (app.icon.hue as HueName) : 'gray';
}

export function appColour(key: ColourKey, yp: YardPalette): string {
  if (key === 'drift') return mix(yp.coral, yp.g[3], 0.3);
  if (key === 'gray') return yp.g[4];
  return yp.hue[key].mid;
}
