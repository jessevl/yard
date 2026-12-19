/**
 * @file client.ts
 * @description The PocketBase client: one instance for the app, the signed-in token kept under the storage key `yard-auth`, and the 401 rule: any 401 means the session is over, so the token is cleared, which signs the app out.
 * Based on drift@62684fe:frontend/src/api/client.ts (Drift asks before signing out; Yard's sessions are short-lived admin sessions, so it signs out at once).
 * Used by: the other files of src/api only. Components and stores import from `@/api`.
 */
import PocketBase, { BaseAuthStore } from 'pocketbase';
import { createKeepSignedInStore } from '@frameer/auth';

/** localStorage key of the signed-in admin's token and record. */
export const AUTH_STORAGE_KEY = 'yard-auth';

/** The server is on the same origin in production, and behind the Vite proxy in development. */
function backendUrl(): string {
  return typeof window === 'undefined' ? '' : window.location.origin;
}

const authStore = createKeepSignedInStore(BaseAuthStore, AUTH_STORAGE_KEY);
export const pb = new PocketBase(backendUrl(), authStore);

/** Chooses where the next sign-in's session is kept: checked, in localStorage; unchecked, in sessionStorage so it ends when the tab or window closes. Call it before signing in. */
export function setKeepSignedIn(keep: boolean): void {
  authStore.setKeepSignedIn(keep);
}

// Requests that overlap must not cancel each other.
pb.autoCancellation(false);

// SDK 0.29 also clears the signed-in state on any 401. Yard already does that below, so the
// SDK's own clearing is turned off to keep one place in charge.
pb.autoClearAuthStore(false);

// Only 401 means the session ended. 403 is a permission problem, 400 a validation error, 429 a rate limit.
pb.afterSend = (response, data) => {
  if (response.status === 401) pb.authStore.clear();
  return data;
};

/** True when a token is present and not expired (checked locally). */
export function isAuthenticated(): boolean {
  return pb.authStore.isValid;
}

/** Subscribes to sign-in and sign-out. The callback gets whether a valid session exists. Returns the unsubscribe function. */
export function onAuthChange(callback: (isValid: boolean) => void): () => void {
  return pb.authStore.onChange(() => callback(pb.authStore.isValid));
}
