/**
 * @file host_.hardware.tsx
 * @description The /host/hardware route: Hardware.
 */
import { createFileRoute } from '@tanstack/react-router';
import { HardwarePage } from '@/features/host/HardwarePage';

export const Route = createFileRoute('/host_/hardware')({
  component: HardwarePage,
});
