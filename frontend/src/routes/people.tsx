/**
 * @file people.tsx
 * @description The /people route: people, one account each for Yard, Linux and Samba.
 */
import { createFileRoute } from '@tanstack/react-router';
import { PeoplePage } from '@/features/people/PeoplePage';

export const Route = createFileRoute('/people')({
  component: PeoplePage,
});
