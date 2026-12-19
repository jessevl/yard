/**
 * @file main.tsx
 * @description Entry point: mounts the router; the root route decides between setup, sign-in and the app.
 */
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { RouterProvider } from '@tanstack/react-router';
import { createAppRouter, preloadPagesWhenIdle } from './router';
import './index.css';

const router = createAppRouter();

preloadPagesWhenIdle(router);

const root = document.getElementById('root');
if (root) {
  createRoot(root).render(
    <StrictMode>
      <RouterProvider router={router} />
    </StrictMode>,
  );
}
