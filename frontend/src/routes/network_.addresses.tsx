/**
 * @file network_.addresses.tsx
 * @description The /network/addresses route: Addresses, a page of the Network pane. Not nested under /network, so Routes stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { NetworkPage } from '@/features/network/NetworkPage';

export const Route = createFileRoute('/network_/addresses')({
  component: () => <NetworkPage tab="addresses" />,
});
