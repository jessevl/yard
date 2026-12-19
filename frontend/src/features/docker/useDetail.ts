/**
 * @file useDetail.ts
 * @description Reads a Docker panel's detail when its row changes. The row's own fields show meanwhile; `error` is the server's words.
 * Used by: the four Docker panels.
 */
import { useEffect, useState } from 'react';
import { requestErrorMessage } from '@/api';

/** Reads a panel's detail when the row changes. The row's own fields show meanwhile; `error` is the server's words. */
export function useDetail<T>(key: string, load: () => Promise<T>, version = 0): { data: T | null; error: string | null } {
  const [state, setState] = useState<{ key: string; data: T | null; error: string | null }>({ key: '', data: null, error: null });
  useEffect(() => {
    let live = true;
    load().then(
      (data) => live && setState({ key, data, error: null }),
      (error: unknown) => live && setState({ key, data: null, error: requestErrorMessage(error, 'Yard could not read the details.') }),
    );
    return () => {
      live = false;
    };
    // `load` is a fresh closure on every render; the key and version say when to read again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, version]);
  return state.key === key ? { data: state.data, error: state.error } : { data: null, error: null };
}
