/**
 * @file network.tsx
 * @description The /network route: Routes, the first page of the Network pane (Addresses, Away from home, From the internet and Connection have their own routes).
 */
import { createFileRoute } from '@tanstack/react-router';
import { NetworkPage } from '@/features/network/NetworkPage';

export const Route = createFileRoute('/network')({
  component: NetworkPage,
});
