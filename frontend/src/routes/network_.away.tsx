/**
 * @file network_.away.tsx
 * @description The /network/away route: Away from home, a page of the Network pane. Not nested under /network, so Routes stays a page of its own.
 */
import { createFileRoute } from '@tanstack/react-router';
import { NetworkPage } from '@/features/network/NetworkPage';

export const Route = createFileRoute('/network_/away')({
  component: () => <NetworkPage tab="away" />,
});
