/**
 * @file __root.tsx
 * @description The root route: the root layout decides between setup, sign-in and the app shell, which renders the matched route in its stage.
 */
import { createRootRoute } from '@tanstack/react-router';
import { RootLayout } from '@/shell/RootLayout';

export const Route = createRootRoute({
  component: RootLayout,
});
