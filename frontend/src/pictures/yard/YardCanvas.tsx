/**
 * @file YardCanvas.tsx
 * @description The yard as a canvas: keeps the start time of each event (a lift, a hovered row) in a ref so an event begins on the first frame that draws it, shows the real hour's sun unless a screen asks for another, and repaints only when the quantised model or the part of the evening changes.
 * Used by: pictures/yard/index.tsx (lazy; never imported statically from a feature).
 */
import { useCallback, useEffect, useRef } from 'react';
import { sunAt } from '@frameer/clay/clay';
import type { ClayDraw } from '@frameer/clay/ClayCanvas';
import { ClayPicture } from '../kit/ClayPicture';
import { lateOf } from '@frameer/clay/draw';
import { yardPalette } from '../kit/palette';
import { drawYard } from './drawYard';
import type { YardModel } from './model';

const hourNow = () => new Date().getHours() + new Date().getMinutes() / 60;

export function YardCanvas({ model, hour }: { model: YardModel; hour?: number }) {
  const starts = useRef(new Map<string, number>());

  // A new crane app or a new hovered row is a new event: forget the old start times of that kind.
  useEffect(() => {
    for (const key of [...starts.current.keys()]) if (key.startsWith('lift:') && key !== `lift:${model.crane}`) starts.current.delete(key);
  }, [model.crane]);
  useEffect(() => {
    for (const key of [...starts.current.keys()]) if (key.startsWith('hover:')) starts.current.delete(key);
  }, [model.hovered]);

  const draw = useCallback<ClayDraw>(
    (ctx, frame) => {
      const pal = hour === undefined ? frame.pal : { ...frame.pal, sun: sunAt(hour) };
      const yp = yardPalette(pal);
      const seen = (key: string) => {
        const known = starts.current.get(key);
        if (known !== undefined) return known;
        starts.current.set(key, frame.now);
        return frame.now;
      };
      return drawYard(ctx, { ...frame, pal: yp }, model, { hour: hour ?? hourNow(), seen, yp });
    },
    [model, hour],
  );

  return <ClayPicture draw={draw} version={JSON.stringify({ model, hour: hour ?? lateOf(hourNow()) })} />;
}
