/**
 * @file links.ts
 * @description Where an alert or activity link leads in this UI. The server's links are UI paths (docs/api/alerts.md); an entry without one falls back to a list.
 * Used by: the attention strip, the Alerts page and the activity lists.
 */

export function linkHref(link: string, fallback = '/alerts'): string {
  return link || fallback;
}
