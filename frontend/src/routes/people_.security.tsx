/**
 * @file people_.security.tsx
 * @description The /people/security route: authenticators and how sign-in is protected.
 */
import { createFileRoute } from '@tanstack/react-router';
import { SecurityPage } from '@/features/people/SecurityPage';

export const Route = createFileRoute('/people_/security')({
  component: SecurityPage,
});
