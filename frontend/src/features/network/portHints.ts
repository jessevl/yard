/**
 * @file portHints.ts
 * @description One line per common router on where to forward a port to this box. They point to the right setting, not a step list (menus differ between versions); "Other" falls back to the steps the server gives.
 * Used by: OpeningCard.
 */
export const ROUTER_CHOICES = ['UniFi', 'FRITZ!Box', 'OpenWrt', 'Other'] as const;
export type RouterChoice = (typeof ROUTER_CHOICES)[number];

export function portHint(router: RouterChoice, ports: readonly number[], lan: string): string | null {
  const list = ports.join(' and ');
  const to = lan || 'this box';
  switch (router) {
    case 'UniFi':
      return `Settings → Routing → Port Forwarding: add TCP ${list} to ${to}.`;
    case 'FRITZ!Box':
      return `Internet → Permit Access → Port Sharing: add a device, choose this box, TCP ${list}.`;
    case 'OpenWrt':
      return `Network → Firewall → Port Forwards: external port ${list}, internal address ${to}.`;
    default:
      return null;
  }
}
