/**
 * @file network_.internet.tsx
 * @description The /network/internet route: From the internet, a page of the Network pane. Not nested under /network, so Routes stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { NetworkPage } from '@/features/network/NetworkPage';

export const Route = createFileRoute('/network_/internet')({
  component: () => <NetworkPage tab="internet" />,
});
