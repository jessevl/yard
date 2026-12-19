/**
 * @file MediaMark.tsx
 * @description A media app's glass tile as an inline SVG. Beside the app's name it is decoration (the default); on its own pass `named` and it is an image labelled with the app's name. Each instance gets its own gradient ids from `useId`.
 * Used by: PrebuiltRow, the media sheet and the setup progress.
 */
import { useId, useMemo } from 'react';
import { MEDIA_NAMES, isMediaId, mediaTile } from './mediaMarks';

export function MediaMark({ id, size = 28, named = false }: { id: string; size?: number; named?: boolean }) {
  const key = useId();
  const svg = useMemo(() => (isMediaId(id) ? mediaTile(id, size, key, named ? MEDIA_NAMES[id] : undefined) : ''), [id, size, key, named]);
  if (!svg) return null;
  return <span className="inline-flex flex-shrink-0" style={{ width: size, height: size }} data-testid={`media-mark-${id}`} dangerouslySetInnerHTML={{ __html: svg }} />;
}
