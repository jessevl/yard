/**
 * @file host_.terminal.tsx
 * @description The /host/terminal route: the host terminal.
 */
import { createFileRoute } from '@tanstack/react-router';
import { HostTerminalPage } from '@/features/host/HostTerminalPage';

export const Route = createFileRoute('/host_/terminal')({
  component: HostTerminalPage,
});
