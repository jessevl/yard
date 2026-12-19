/**
 * @file touch.ts
 * @description Whether the main pointer is a finger. Keyboard hints ("/", Esc) are left out on such devices, where no keyboard is at hand.
 * Used by: the Apps search box.
 */
export function isTouch(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches;
}
