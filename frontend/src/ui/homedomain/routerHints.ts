/**
 * @file routerHints.ts
 * @description One line per common router or DNS box on where to allow a home address for the domain (DNS rebinding protection). "Other" falls back to the hint the server gives. These are pointers to the right setting, not step lists: menus differ between versions.
 * Used by: Stations.
 */
export const ROUTERS = ['UniFi', 'FRITZ!Box', 'OpenWrt', 'Pi-hole', 'AdGuard Home', 'Other'] as const;
export type RouterName = (typeof ROUTERS)[number];

export function routerHint(router: RouterName, domain: string, fallback: string): string {
  switch (router) {
    case 'UniFi':
      return `UniFi does not block home addresses by itself. If ${domain} still fails, look for DNS filtering or a DNS server set on the network.`;
    case 'FRITZ!Box':
      return `Home Network → Network → Network Settings: add ${domain} to the DNS rebind protection exceptions.`;
    case 'OpenWrt':
      return `Network → DHCP and DNS → Domain whitelist: add ${domain}.`;
    case 'Pi-hole':
      return `Pi-hole answers it as is. If it fails, the router upstream blocks it: allow ${domain} there.`;
    case 'AdGuard Home':
      return `AdGuard Home answers it as is. If it fails, the upstream DNS (often the router) blocks it: allow ${domain} there.`;
    default:
      return fallback;
  }
}
