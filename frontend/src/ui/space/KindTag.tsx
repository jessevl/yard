/**
 * @file KindTag.tsx
 * @description A square of the kind's colour and its word on paper-3. The word is always there, so colour is never alone.
 * Used by: the Disks and Apps screens.
 */
import type { ReactNode } from 'react';
import type { MeterLevel } from '@/ui/meterLevel';
import { kindClass, type SpaceKind } from './kinds';

export function KindTag({ kind, level = 'normal', children }: { kind: SpaceKind; level?: MeterLevel; children: ReactNode }) {
  return (
    <span className={`sp-kind ${kindClass(kind)}`} data-level={level}>
      <span className="sp-sq" aria-hidden="true" />
      {children}
    </span>
  );
}
