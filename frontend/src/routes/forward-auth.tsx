/**
 * @file forward-auth.tsx
 * @description The /forward-auth route: where the proxy sends a browser that must sign in to Yard before it may open an app. Signed-out visitors get the sign-in screen at this same address first.
 */
import { createFileRoute } from '@tanstack/react-router';
import { ForwardAuthPage } from '@/features/network/ForwardAuthPage';

export const Route = createFileRoute('/forward-auth')({
  component: () => <ForwardAuthPage />,
});
