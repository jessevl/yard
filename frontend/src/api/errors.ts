/**
 * @file errors.ts
 * @description What a failed request says to the person: the server's own message as it came (Yard's handlers write messages for people, rate limits included), field errors when PocketBase sends them, or a fallback for network failures.
 * Based on drift@62684fe:frontend/src/stores/authStore.ts (`requestErrorMessage`).
 * Used by: the auth store and the setup and sign-in screens, through `@/api`.
 */
import { ClientResponseError } from 'pocketbase';

/** The HTTP status of a failed request; 0 when the server was not reached. */
export function statusOf(error: unknown): number {
  return error instanceof ClientResponseError ? error.status : 0;
}

/** The message to show for a failed request. */
export function requestErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof ClientResponseError) {
    if (error.status === 0) return fallback;
    const fields = Object.entries(error.response.data ?? {})
      .map(([field, detail]) => {
        const message = typeof detail === 'object' && detail !== null && 'message' in detail ? String(detail.message) : '';
        return message ? `${field}: ${message}` : '';
      })
      .filter(Boolean);
    if (fields.length > 0) return fields.join(' ');
    if (error.response.message) return String(error.response.message);
  }
  return fallback;
}

/** What a person reads for a server's field message ("Value must be unique."). */
function plainField(message: string): string {
  if (/must be unique/i.test(message)) return 'This name is already taken. Choose another.';
  if (/cannot be blank|is required/i.test(message)) return 'Fill this in.';
  return message;
}

/** The fields the server refused, by the form's own field names, each with a sentence for that field; empty when the error names none. */
export function fieldMessages(error: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (!(error instanceof ClientResponseError) || error.status === 0) return out;
  const alias: Record<string, string> = { linuxName: 'name', totpCode: 'code' };
  for (const [field, detail] of Object.entries(error.response.data ?? {})) {
    const message = typeof detail === 'object' && detail !== null && 'message' in detail ? String(detail.message) : '';
    if (message) out[alias[field] ?? field] = plainField(message);
  }
  return out;
}
