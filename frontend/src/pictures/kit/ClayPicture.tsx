/**
 * @file ClayPicture.tsx
 * @description The one wrapper of Frameer's ClayCanvas every Yard scene uses. It is never `live` (pictures are still; a draw returns true only while an event plays), and it imports clay.css so the lean and squash on touch work.
 * Used by: every scene's *Canvas.tsx (never imported from a feature, so the clay kit stays in lazy chunks).
 */
import '@frameer/styles/clay.css';
import { ClayCanvas, type ClayDraw } from '@frameer/clay/ClayCanvas';

export function ClayPicture({ draw, version, alive = true }: { draw: ClayDraw; version?: unknown; alive?: boolean }) {
  return <ClayCanvas draw={draw} version={version} alive={alive} />;
}
