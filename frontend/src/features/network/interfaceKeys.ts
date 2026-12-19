/**
 * @file interfaceKeys.ts
 * @description The ?open= keys of the Interfaces page: `nic:<name>` for an interface and `port:<protocol>:<address>:<port>` for a listening port.
 * Used by: ConnectionPage and InterfacePanels.
 */
import type { ListeningPort, NetInterface } from '@/api';

export const nicKey = (nic: NetInterface) => `nic:${nic.name}`;
export const portKey = (port: ListeningPort) => `port:${port.protocol}:${port.address}:${port.port}`;
