/**
 * @file authorize.tsx
 * @description The /authorize route: where a suite app sends the browser to sign in with Yard. The root layout shows it for any signed-in person, before the shell.
 */
import { createFileRoute } from '@tanstack/react-router';
import { AuthorizePage } from '@/features/authorize/AuthorizePage';

export const Route = createFileRoute('/authorize')({
  component: AuthorizePage,
});
