/**
 * @file useStorageMap.ts
 * @description Gives a screen the storage map and keeps it current: it loads on mount and again whenever the `disks` or `backups` topic speaks (a disk's use, a backup run and a mark as not needed all end there).
 * Used by: the Disks, Overview, App detail and deploy screens.
 */
import { useEffect } from 'react';
import { useStorageMapStore } from '@/stores/storageMapStore';
import { useTopic } from './useTopic';

export function useStorageMap() {
  const map = useStorageMapStore((s) => s.map);
  const error = useStorageMapStore((s) => s.error);
  useEffect(() => {
    void useStorageMapStore.getState().load();
  }, []);
  const reload = () => void useStorageMapStore.getState().load();
  useTopic('disks', reload);
  useTopic('backups', reload);
  return { map, error };
}
