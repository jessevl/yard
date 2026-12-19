/**
 * @file PersonTile.tsx
 * @description A person's initial on a tile in the person's own hue (the `.me` tile).
 * Used by: the People table and the person panel.
 */
import type { CSSProperties } from 'react';
import type { Person } from '@/api';
import { hueOf } from '@/lib/hue';
import { initialOf } from './peopleText';

export function PersonTile({ person, size = 36 }: { person: Pick<Person, 'name' | 'linuxName'>; size?: number }) {
  const hue = hueOf(person.linuxName);
  const style = { width: size, height: size, fontSize: size * 0.4, background: `var(--hue-${hue}-fill)`, color: `var(--hue-${hue}-ink)` } as CSSProperties;
  return (
    <span aria-hidden="true" className="grid flex-shrink-0 place-items-center rounded-full font-[650]" style={style}>
      {initialOf(person)}
    </span>
  );
}
