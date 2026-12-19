# The Yard mark

The mark is **one shipping container**: the card itself is the container (Frameer's `land` card), with five ribs in the suite's line as its only drawing, and more containers stacked behind it up and to the right. It is drawn with the other suite marks by Frameer's `icons/suiteMark.ts` (each app's card takes the shape of what it is, one moving part, sheets only where the app holds many of something), so the icon files and the mark in the UI never differ.

Rendered drawings: [mark/](mark/) (512 px SVG).

## Glyph (24-unit grid, centred on 12,12)

| Part | Geometry | Paint |
|---|---|---|
| Ribs | five strokes `M{x} 7.6v8.8` at x 5.4, 8.7, 12, 15.3 and 18.6, round caps, class `m1` | the drawing's paint, at the stroke width below |

The glyph sits centred on the card. Sheets: `upright` (two, the card's own shape again, 0.92 and 0.84 scale, stepping 30 and 60 up and to the right on the 512 grid).

## Drawings by size

| Drawing | Sizes | Built from | Paint | Stroke | Glyph scale in the 512 grid |
|---|---|---|---|---|---|
| Full | 48 px and up | the two sheets, glass card, shadow | ink gradient (`ink24`) | 2.5 | 12 |
| Paper | 20–47 px, the rail, 32 and 48 px icons | the card flat in white with a coral edge, no sheets | coral `#D54A33` | 2.9 | 13.5 |
| Tile | 16 px, the small icon on a light tab | the card itself as the coral tile, no sheets | cream `#FFF7F1` | 2.9 | 13.5 |
| Favicon | `favicon.svg` | Tile on a light tab bar, Paper on a dark one (`prefers-color-scheme` inside the SVG) | as each | | |
| Backdrop / maskable | app icons | the suite's home tile (Frameer's `homeTile`) with the Full drawing | as Full | 2.5 | 12 |
| Mono | Safari mask | the card's outline, stroke 22, with the ribs | `#111` | 2.4 | 12 |

## Motion

The ribs are the moving part (`m1`; Frameer's `styles/suite-mark.css`, `yard-motion.css` for the rest): on hover or focus the mark lifts 1.5 px and the ribs rise 1.2 grid units; while working (deploying, updating, a backup running) the ribs bob every 2.2 s, phase-aligned to `performance.now()` through `--beat-delay` so the yard's crane moves with them. Reduced motion stops all of it.

## Files

`npm run icons` writes `app-icon.svg`, `app-icon-maskable.svg`, `app-icon-no-backdrop.svg` (Full), `app-icon-rail.svg` (Paper), `app-icon-small.svg` (Tile), `app-icon-outline.svg` (Mono), `favicon.svg`, and the PNGs (`icon-16` Tile, `icon-32` and `icon-48` Paper, `icon-72` … `icon-512`, maskable and dark).
