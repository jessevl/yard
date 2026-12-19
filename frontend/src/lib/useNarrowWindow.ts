/**
 * @file useNarrowWindow.ts
 * @description Whether the window is narrower than a width, following resizes, for screens that give up a lower-priority column when a side sheet leaves their table too little room.
 * Used by: the Shares table.
 */
import { useEffect, useState } from 'react';

export function useNarrowWindow(below: number): boolean {
  const [narrow, setNarrow] = useState(() => window.innerWidth < below);
  useEffect(() => {
    const onResize = () => setNarrow(window.innerWidth < below);
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, [below]);
  return narrow;
}
