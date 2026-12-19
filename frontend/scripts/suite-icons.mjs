/**
 * @file suite-icons.mjs
 * @description Refreshes src/icons/suite from the sibling repos (../drift, ../harbour, ../lighthouse, ../reel next to Yard's repo, or the paths in YARD_SIBLINGS as "drift=/path,harbour=/path"): each app's own `app-icon-no-backdrop.svg` (the white paper icon without the backdrop sheets, used at every size). A repo that is not there is skipped; the committed copies stay. The icons are shown as images, so their SVG ids cannot clash.
 *
 * Usage: npm run suite-icons
 */
import { copyFileSync, existsSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const OUT = join(HERE, '../src/icons/suite');
const SIBLINGS = join(HERE, '../../..');

const overrides = Object.fromEntries((process.env.YARD_SIBLINGS ?? '').split(',').filter(Boolean).map((pair) => pair.split('=')));
const FILES = { 'app-icon-no-backdrop.svg': 'icon.svg' };

for (const id of ['drift', 'harbour', 'lighthouse', 'reel']) {
  const icons = join(resolve(overrides[id] ?? join(SIBLINGS, id)), 'frontend/public/icons');
  if (!existsSync(icons)) {
    console.log(`${id}: no repo at ${icons}, keeping the committed copies`);
    continue;
  }
  for (const [from, to] of Object.entries(FILES)) {
    copyFileSync(join(icons, from), join(OUT, `${id}-${to}`));
    console.log(`${id}: ${from} copied`);
  }
}
