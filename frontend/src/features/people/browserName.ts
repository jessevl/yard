/**
 * @file browserName.ts
 * @description A user agent as a person reads it: "Firefox on Windows".
 * Used by: the Sessions screen.
 */
export function browserName(agent: string): string {
  const browser = /Edg\//.test(agent) ? 'Edge' : /Firefox\//.test(agent) ? 'Firefox' : /Chrome\//.test(agent) ? 'Chrome' : /Safari\//.test(agent) ? 'Safari' : '';
  const system = /Windows/.test(agent) ? 'Windows' : /iPhone|iPad/.test(agent) ? 'iOS' : /Android/.test(agent) ? 'Android' : /Mac OS X/.test(agent) ? 'macOS' : /Linux/.test(agent) ? 'Linux' : '';
  if (browser && system) return `${browser} on ${system}`;
  return browser || system || 'Unknown browser';
}
