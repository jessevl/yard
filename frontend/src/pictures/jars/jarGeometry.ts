/**
 * @file jarGeometry.ts
 * @description The geometry of the SVG jar (viewBox 0 0 80 104): the glass runs from y 20 to the base at y 88, the liquid is stacked by kind from the bottom ('other' always lowest), every layer a front band with a curved top, so the layer above sits on its seam. Pure, so the stacking is tested without a DOM.
 * Used by: pictures/jars/JarSvg.
 */
import type { SpaceKind } from '@/ui/space/kinds';

export interface JarLayer {
  kind: SpaceKind;
  /** Share of the whole disk, 0 to 100. */
  percent: number;
}

export interface DrawnLayer {
  kind: SpaceKind;
  /** The y of the band's bottom and top edge. */
  yb: number;
  yt: number;
  /** The band as a path: a front curve at the bottom, straight sides, a back curve on top. */
  d: string;
  /** The seam on the layer's bottom edge, drawn for every layer above the first. */
  seam: string | null;
}

export type JarSize = 'large' | 'small';

/** Pixel widths: a large jar on the Disks page, a small one beside a row; any width from 14 to 72 reads. */
export const JAR_WIDTH: Record<JarSize, number> = { large: 72, small: 40 };

export const GLASS_TOP = 26;
export const GLASS_BASE = 88;
const GLASS_HEIGHT = GLASS_BASE - GLASS_TOP;
const MIN_BAND = 3.2;

/** The layers the jar shows: the given ones scaled so they add up to the stepped level, or one 'files' layer at the level. */
export function layersFor(level: number, layers?: readonly JarLayer[]): JarLayer[] {
  const target = Math.max(0, Math.min(1, level)) * 100;
  const sum = layers?.reduce((s, l) => s + Math.max(0, l.percent), 0) ?? 0;
  if (!layers || sum <= 0) return target > 0 ? [{ kind: 'files', percent: target }] : [];
  const k = target / sum;
  return layers.filter((l) => l.percent > 0).map((l) => ({ kind: l.kind, percent: l.percent * k }));
}

const f = (n: number) => n.toFixed(1);

/** Stacks the layers from the bottom ('other' first), each at least a thin band tall. */
export function stackLayers(layers: readonly JarLayer[]): DrawnLayer[] {
  const ordered = [...layers].sort((a, b) => Number(b.kind === 'other') - Number(a.kind === 'other'));
  const out: DrawnLayer[] = [];
  let acc = 0;
  for (const layer of ordered) {
    if (layer.percent <= 0) continue;
    const yb = GLASS_BASE - (GLASS_HEIGHT * acc) / 100;
    acc = Math.min(100, acc + layer.percent);
    let yt = GLASS_BASE - (GLASS_HEIGHT * acc) / 100;
    if (yb - yt < MIN_BAND) yt = yb - MIN_BAND;
    out.push({
      kind: layer.kind,
      yb,
      yt,
      d: `M11 ${f(yb)}A29 7.5 0 0 0 69 ${f(yb)}V${f(yt)}A29 7.5 0 0 1 11 ${f(yt)}Z`,
      seam: out.length > 0 ? `M11 ${f(yb)}A29 7.5 0 0 0 69 ${f(yb)}` : null,
    });
  }
  return out;
}
