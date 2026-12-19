/**
 * @file domainName.ts
 * @description The home domain's name for a route: while a home domain is set, a route's real address is `<prefix>.<domain>` for its `<prefix>.local` name (one prefix, two names; Yard's own name too) and its `.local` name is the secondary one. Reads the status the server already computes (`apps`), so the names are never rebuilt here.
 * Used by: RouteRows, RouteEditor and the app panel.
 */
import { useEffect } from 'react';
import { useHomeDomainStore } from '@/stores/homeDomainStore';

/** The name under the home domain that a `.local` name gives (`photos.local` becomes `photos.<domain>`), computed live as the name is typed; null without a home domain or for a name that is not `.local`. */
export function useDomainOf(): (host: string) => string | null {
  const status = useHomeDomainStore((s) => s.status);
  useEffect(() => {
    const store = useHomeDomainStore.getState();
    if (!store.status) void store.refresh();
  }, []);
  return (host) => {
    const label = host.trim().toLowerCase().replace(/\.local$/, '');
    if (!status?.configured || !status.domain || label === host.trim().toLowerCase() || !label) return null;
    return `${label}.${status.domain}`;
  };
}

/** The name Yard itself is opened at: its name under the home domain while one is set (the server's `apps` entry for "yard"), else the name this page was opened with. */
export function useYardHost(): string {
  const status = useHomeDomainStore((s) => s.status);
  useEffect(() => {
    const store = useHomeDomainStore.getState();
    if (!store.status) void store.refresh();
  }, []);
  const yard = status?.configured ? status.apps.find((a) => a.app === 'yard')?.host : undefined;
  return yard || window.location.host;
}
