/**
 * @file vitest.setup.ts
 * @description Global Vitest setup: jest-dom matchers, DOM cleanup after each test, and a `matchMedia` jsdom lacks. Tests set `globalThis.__media` to choose which queries match (the phone shell, a dark system theme).
 */
import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach } from 'vitest';

declare global {
  var __media: (query: string) => boolean;
}

globalThis.__media = () => false;

Object.defineProperty(window, 'matchMedia', {
  writable: true,
  value: (query: string) => ({
    get matches() {
      return globalThis.__media(query);
    },
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  }),
});

// The router restores scroll positions; jsdom has no scrolling.
window.scrollTo = () => undefined;

afterEach(() => {
  cleanup();
  globalThis.__media = () => false;
  localStorage.clear();
});

// jsdom has no canvas: getContext logs "not implemented" and returns null. Pictures (Frameer's ClayCanvas) draw on mount, so give every canvas a context that accepts any call and draws nothing, with blank image data for the paper grain.
function stubContext(): CanvasRenderingContext2D {
  const gradient = { addColorStop: () => undefined };
  const state: Record<string | symbol, unknown> = {};
  return new Proxy(state, {
    get: (target, key) => {
      if (key === 'canvas') return { width: 400, height: 300 };
      if (key === 'measureText') return () => ({ width: 10 });
      if (key === 'createLinearGradient' || key === 'createRadialGradient') return () => gradient;
      if (key === 'createImageData' || key === 'getImageData') {
        return (...args: number[]) => {
          const [w, h] = key === 'getImageData' ? [args[2], args[3]] : [args[0], args[1]];
          return { width: w, height: h, data: new Uint8ClampedArray(Math.max(0, w * h * 4)) };
        };
      }
      if (key in target) return target[key];
      return typeof key === 'symbol' ? undefined : () => undefined;
    },
    set: (target, key, value) => {
      target[key] = value;
      return true;
    },
  }) as unknown as CanvasRenderingContext2D;
}
HTMLCanvasElement.prototype.getContext = (() => stubContext()) as unknown as HTMLCanvasElement['getContext'];
// Paper's grain is drawn into image data and turned into a data URL; jsdom implements neither.
HTMLCanvasElement.prototype.toDataURL = () => 'data:image/png;base64,';

// jsdom has no EventSource; PocketBase's realtime opens one when a screen subscribes. This one never connects.
class SilentEventSource {
  readyState = 0;
  url: string;
  constructor(url: string) {
    this.url = url;
  }
  addEventListener() {}
  removeEventListener() {}
  close() {
    this.readyState = 2;
  }
}
if (!('EventSource' in globalThis)) Object.defineProperty(globalThis, 'EventSource', { writable: true, value: SilentEventSource });
