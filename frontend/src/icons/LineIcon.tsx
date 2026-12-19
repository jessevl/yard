/**
 * @file LineIcon.tsx
 * @description Drift's line icon (Frameer's LineIcon) with Yard's one own drawing (`move`) registered: importing this file loads yardLine.ts, so every screen can draw it by name beside Frameer's set.
 * Why: the drawing is Yard's, the component is shared; one import path keeps a screen from rendering before they are registered.
 * Used by: the rail, the panes, the phone tab bar and the section empty states.
 */
import './yardLine';

export { LineIcon, type LineName } from '@frameer/icons/LineIcon';
