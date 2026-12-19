/**
 * @file account.tsx
 * @description The /account route: Your account, for every signed-in person. Suite apps send people here to change their name, e-mail, password and two-step sign-in.
 */
import { createFileRoute } from '@tanstack/react-router';
import { AccountPage } from '@/features/account/AccountPage';

export const Route = createFileRoute('/account')({
  component: AccountPage,
});
