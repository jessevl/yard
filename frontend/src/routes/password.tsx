/**
 * @file password.tsx
 * @description The /password route: anyone with an account changes their own password, with no Yard session. The root layout shows this page before sign-in too.
 */
import { createFileRoute } from '@tanstack/react-router';
import { PasswordPage } from '@/features/auth/PasswordPage';

export const Route = createFileRoute('/password')({
  component: PasswordPage,
});
