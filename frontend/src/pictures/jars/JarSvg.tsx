/**
 * @file JarSvg.tsx
 * @description One disk as a glass jar in SVG: glass, the liquid stacked by kind from the bottom with a seam between layers and a lighter top ellipse, a shine stripe and the lid. A hairline crack and an orange (or red) light when SMART watches the disk, a dashed jar when it is not attached or not set up (`new` adds a plus), a dark lid while it sleeps, no lid for a bare filesystem. The liquid takes the level colour (coral, orange from 80%, red over 90%). Strokes widen below about 40 px so the jar still reads at 14 px. Decoration only (aria-hidden): the page says the use and state in words.
 * Used by: pictures/jars (DiskJar, FilesystemJar).
 */
import { useId } from 'react';
import { kindClass } from '@/ui/space/kinds';
import { meterLevel } from '@/ui/meterLevel';
import { layersFor, stackLayers, type JarLayer } from './jarGeometry';
import type { JarModel } from './model';

interface JarSvgProps {
  /** Width in px, 14 to 72; the height follows. */
  width: number;
  model?: JarModel;
  layers?: readonly JarLayer[];
  /** `new` is a dashed jar with a plus: a disk that is not set up. */
  variant?: 'new';
  className?: string;
}

const GLASS = 'M10 20V88A30 8 0 0 0 70 88V20';

export function JarSvg({ width, model, layers, variant, className }: JarSvgProps) {
  const id = useId().replace(/:/g, '');
  const height = Math.round((width * 104) / 80);
  const px = 80 / width; // viewBox units per device pixel
  const hair = Math.max(1.1, px);
  const dash = Math.max(1, px / 1.5);
  const ghost = variant === 'new' || !!model?.offline;
  const lid = model?.lid ?? true;
  const common = { className, width, height, viewBox: '0 0 80 104', 'aria-hidden': true as const, focusable: false, style: { flex: 'none' as const } };

  const defs = (
    <defs>
      <radialGradient id={`s${id}`}>
        <stop offset="0" stopColor="var(--jar-shadow)" />
        <stop offset="1" stopColor="var(--jar-shadow)" stopOpacity="0" />
      </radialGradient>
      <linearGradient id={`g${id}`} x1="0" x2="1">
        <stop offset="0" stopColor="var(--jar-gloss)" stopOpacity=".18" />
        <stop offset=".55" stopColor="var(--jar-gloss)" stopOpacity="0" />
        <stop offset="1" stopColor="var(--jar-gloss-edge)" stopOpacity=".07" />
      </linearGradient>
    </defs>
  );

  if (ghost) {
    const dashed = { fill: 'none', stroke: 'var(--ink-3)', strokeWidth: Math.max(1.4, px), strokeDasharray: `${4 * dash} ${3.5 * dash}` };
    return (
      <svg {...common} data-variant={variant ?? 'offline'}>
        {defs}
        <ellipse cx="40" cy="95" rx="33" ry="6.5" fill={`url(#s${id})`} />
        <path d={GLASS} {...dashed} />
        <ellipse cx="40" cy="15" rx="31" ry="8.5" {...dashed} />
        {variant === 'new' ? <path d="M40 46v18M31 55h18" stroke="var(--ink-3)" strokeWidth={Math.max(2.2, 1.3 * px)} strokeLinecap="round" /> : null}
      </svg>
    );
  }

  const m = model ?? { level: 0, percent: 0, crack: false, failed: false, offline: false, sleeping: false, lid: true };
  const drawn = stackLayers(layersFor(m.level, layers));
  const top = drawn[drawn.length - 1];
  const light = m.failed ? 'var(--hue-red-stroke)' : 'var(--hue-orange-stroke)';
  return (
    <svg {...common} data-level={meterLevel(m.percent)}>
      {defs}
      <ellipse cx="40" cy="95" rx="33" ry="6.5" fill={`url(#s${id})`} />
      <path d={`${GLASS}Z`} fill="var(--jar-glass)" />
      {drawn.map((layer) => (
        <g key={layer.kind} className={kindClass(layer.kind)}>
          <path className="sp-jar-liq" d={layer.d} />
          {layer.seam ? <path d={layer.seam} fill="none" stroke="var(--jar-seam)" strokeWidth={Math.max(0.9, 0.8 * px)} /> : null}
        </g>
      ))}
      {top ? <ellipse className={`sp-jar-top ${kindClass(top.kind)}`} cx="40" cy={top.yt.toFixed(1)} rx="29" ry="7.5" /> : null}
      <path d={GLASS} fill={`url(#g${id})`} stroke="var(--jar-edge)" strokeWidth={hair} />
      {width >= 24 ? <rect x="17" y="30" width="3.6" height="50" rx="1.8" fill="var(--jar-shine)" /> : null}
      {m.crack ? <path d="M47 36l-4 7 5 4-4 8" fill="none" stroke={light} strokeWidth={Math.max(1.8, 1.2 * px)} strokeLinecap="round" strokeLinejoin="round" /> : null}
      {lid ? (
        <>
          <path d="M9 15v4.5A31 8.5 0 0 0 71 19.5V15" fill={m.sleeping ? 'var(--jar-lid-sleep-2)' : 'var(--jar-lid-2)'} />
          <ellipse cx="40" cy="15" rx="31" ry="8.5" fill={m.sleeping ? 'var(--jar-lid-sleep)' : 'var(--jar-lid)'} />
          {m.crack ? (
            <>
              <circle cx="40" cy="15" r={Math.max(2.6, 1.5 * px)} fill={light} />
              <circle cx="40" cy="15" r={Math.max(5, 2.9 * px)} fill={light} opacity=".22" />
            </>
          ) : null}
        </>
      ) : (
        <ellipse cx="40" cy="20" rx="30" ry="8" fill="none" stroke="var(--jar-edge)" strokeWidth={hair} />
      )}
    </svg>
  );
}
