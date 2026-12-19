/**
 * @file hostNetworkStore.ts
 * @description The network as the host has it, read only: interfaces with how the host configures them, DNS and default routes, and the ports that listen. Nothing here changes the host.
 * Used by: the Network page's Interfaces tab.
 */
import { create } from 'zustand';
import { getHostNetwork, listPorts, requestErrorMessage, type HostNetwork, type ListeningPort } from '@/api';

interface HostNetworkState {
  network: HostNetwork | null;
  ports: ListeningPort[] | null;
  error: string | null;
  load: () => Promise<void>;
}

export const useHostNetworkStore = create<HostNetworkState>()((set) => ({
  network: null,
  ports: null,
  error: null,

  load: async () => {
    const [network, ports] = await Promise.allSettled([getHostNetwork(), listPorts()]);
    const failed = [network, ports].find((r) => r.status === 'rejected');
    set((s) => ({
      network: network.status === 'fulfilled' ? network.value : s.network,
      ports: ports.status === 'fulfilled' ? ports.value : s.ports,
      error: failed && failed.status === 'rejected' ? requestErrorMessage(failed.reason, 'Yard could not read the network of this server.') : null,
    }));
  },
}));
