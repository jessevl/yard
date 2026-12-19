/**
 * @file network_.connection.tsx
 * @description The /network/connection route: Connection, a page of the Network pane. Not nested under /network, so Routes stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { NetworkPage } from '@/features/network/NetworkPage';

export const Route = createFileRoute('/network_/connection')({
  component: () => <NetworkPage tab="connection" />,
});
