/**
 * @file types.ts
 * @description What every layer of the yard receives: the clay, the context, the palette, the model, the frame, the hour, and `seen`, which returns the time a named event was first asked for (kept by the canvas, so an event starts on the first frame that draws it). Layers are called by drawYard at fixed points; later packages fill them without touching the composition.
 * Used by: pictures/yard/layers/*, drawYard.
 */
import type { Clay } from '@frameer/clay/clay';
import type { ClayFrame } from '@frameer/clay/ClayCanvas';
import type { YardPalette } from '../../kit/palette';
import type { YardModel } from '../model';

export interface LayerArgs {
  K: Clay;
  c: CanvasRenderingContext2D;
  yp: YardPalette;
  model: YardModel;
  frame: ClayFrame;
  /** The hour of the day (0..24) the picture shows. */
  hour: number;
  /** The `frame.now` at which `key` was first asked for. */
  seen: (key: string) => number;
}
