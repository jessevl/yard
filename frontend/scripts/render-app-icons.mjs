/**
 * @file render-app-icons.mjs
 * @description Writes Yard's icon files in public/icons from Frameer's suite marks (icons/suiteMark.ts; the file list is icons/suiteIconFiles.ts), per docs/design/mark.md: the SVGs (home-screen tile, maskable, glass card without backdrop, white rail card, coral small tile, Mono for the Safari mask, and the favicon that switches between the coral tile on a light tab bar and the white card on a dark one) and the PNGs the manifest, the browser tab and the home screen use (coral tile at 16 px, white card at 32 and 48, the home-screen tile from 72, maskable and dark).
 * Adapted from drift@62684fe:frontend/scripts/render-app-icons.mjs (Drift's section shortcut pictures are left out; Yard has no shortcuts yet).
 *
 * Usage: npm run icons
 * The kit is plain TypeScript with relative imports only, so Node (24+) loads it directly.
 */
import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';
import { suiteIconPngs, suiteIconSvgs } from '../frameer/src/icons/suiteIconFiles.ts';

const OUT = join(dirname(fileURLToPath(import.meta.url)), '../public/icons');

mkdirSync(OUT, { recursive: true });
for (const [name, svg] of Object.entries(suiteIconSvgs('yard'))) writeFileSync(join(OUT, name), svg);
for (const [file, svg, size] of suiteIconPngs('yard')) {
  await sharp(Buffer.from(svg), { density: 384 }).resize(size, size).png().toFile(join(OUT, file));
  console.log(`wrote ${file}`);
}
console.log('Done.');
