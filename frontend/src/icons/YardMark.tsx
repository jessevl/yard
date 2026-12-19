/**
 * @file YardMark.tsx
 * @description The Yard mark in the UI, as Drift's DriftMark (Frameer's suiteMark): the glass container card with its stack from 48 px, the flat white card below, inlined so the ribs can move. Inside a link or button that is hovered or focused the mark lifts and the ribs rise; with `working` (deploying, updating, a backup running) they bob on their own. Rules in styles/yard-motion.css, off with reduced motion.
 * Used by: the rail, the setup and sign-in frame.
 */
import { useEffect, useId, useMemo, useRef } from 'react';
import { BEAT_MS } from '@/pictures/kit/motion';
import { suiteMarkSvg, suiteVariantForSize } from '../../frameer/src/icons/suiteMark';

export function YardMark({ size, working = false, label = '' }: { size: number; working?: boolean; label?: string }) {
  const prefix = `ym${useId().replace(/[^a-zA-Z0-9]/g, '')}`;
  const svg = useMemo(() => suiteMarkSvg('yard', suiteVariantForSize(size), prefix, { size, label }), [size, prefix, label]);
  const ref = useRef<HTMLSpanElement>(null);
  // When the bob starts, begin it at the beat's current phase (performance.now() % 2.2 s) so the crane in the yard, which reads the same clock, moves with it.
  useEffect(() => {
    if (working) ref.current?.style.setProperty('--beat-delay', `-${performance.now() % BEAT_MS}ms`);
  }, [working]);
  return <span ref={ref} className="yard-mark" data-working={working ? 'true' : undefined} style={{ width: size, height: size }} dangerouslySetInnerHTML={{ __html: svg }} />;
}
