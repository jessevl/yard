/**
 * @file testGlobals.d.ts
 * @description The test-only global that vitest.setup.ts's matchMedia reads: which media queries match in a test (the phone shell, a dark system theme).
 */
declare global {
  var __media: (query: string) => boolean;
}

export {};
