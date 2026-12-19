/**
 * @file people_.sessions.tsx
 * @description The /people/sessions route: where the admin is signed in.
 */
import { createFileRoute } from '@tanstack/react-router';
import { SessionsPage } from '@/features/people/SessionsPage';

export const Route = createFileRoute('/people_/sessions')({
  component: SessionsPage,
});
