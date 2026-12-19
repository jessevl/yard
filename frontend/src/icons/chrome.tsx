/**
 * @file chrome.tsx
 * @description The icons of Yard's buttons, menus, chips and panels: each name a screen imports is a Drift line drawing (`LineIcon`, Frameer's `icons/line/` set; Yard's one own drawing, `move`, is in yardLine.ts), taking the text color of its button and playing its gesture (Frameer's motion.css) when that button, link or row is hovered or focused. The names are the Lucide names the screens always used, so no caller changed; `strokeWidth` is ignored, the weight is the set's. Near-duplicates share one drawing, and the mapping follows Drift's (drift:frontend/src/items/icons/lucide.tsx). No Lucide geometry is left: ESLint forbids `lucide-react`. Add a name here (pointing at a drawing in Frameer's set, or a new one drawn there) rather than drawing an icon in a component.
 * Used by: the shell, the sign-in and setup screens, src/ui and the main screens.
 */
import type { ReactElement, SVGProps } from 'react';
import { LineIcon, type LineName } from './LineIcon';

/** The props an icon takes: the SVG props plus the ones the Lucide components took (`size`, `strokeWidth`). */
export interface YardIconProps extends Omit<SVGProps<SVGSVGElement>, 'ref' | 'name' | 'children' | 'dangerouslySetInnerHTML'> {
  size?: number | string;
  strokeWidth?: number | string;
}

export type YardIcon = ((props: YardIconProps) => ReactElement) & { displayName?: string };

/** A Drift drawing as an icon component: it takes the size, class and aria props the Lucide icon took; the weight is the set's, so `strokeWidth` is dropped. */
export function drawn(name: LineName): YardIcon {
  function YardLine(props: YardIconProps) {
    const { size, strokeWidth, ...rest } = props;
    void strokeWidth;
    return <LineIcon {...rest} name={name} size={typeof size === 'number' ? size : 24} inherit />;
  }
  YardLine.displayName = `YardLine(${name})`;
  return YardLine;
}

export const Activity = drawn('activity');
export const AlertTriangle = drawn('warning');
export const Archive = drawn('archive');
export const ArrowDown = drawn('arrowdown');
export const ArrowLeft = drawn('arrowleft');
export const ArrowUp = drawn('arrowup');
export const Bell = drawn('bell');
export const Azure = drawn('azure');
export const Box = drawn('box');
export const Check = drawn('check');
export const ChevronLeft = drawn('chevronleft');
export const ChevronRight = drawn('chevronright');
export const Clock = drawn('recent');
export const Cloud = drawn('cloud');
export const Copy = drawn('clipboard');
export const Database = drawn('database');
export const Download = drawn('download');
export const ExternalLink = drawn('share');
export const FileIcon = drawn('file');
export const FileText = drawn('text');
export const Film = drawn('film');
export const Folder = drawn('folder');
export const Music = drawn('music');
export const Photo = drawn('photos');
export const Globe = drawn('globe');
export const HardDrive = drawn('mydrive');
export const Home = drawn('home');
export const KeyRound = drawn('key');
export const LayoutGrid = drawn('allboards');
export const Link2 = drawn('copylink');
export const List = drawn('list');
export const Loader2 = drawn('loader');
export const Lock = drawn('lock');
export const LogOut = drawn('logout');
export const User = drawn('people');
export const Monitor = drawn('monitor');
export const Moon = drawn('moon');
export const PanelRight = drawn('panel');
export const Pause = drawn('pause');
export const Pencil = drawn('rename');
export const Play = drawn('play');
export const Plus = drawn('plus');
export const RefreshCw = drawn('refresh');
export const RotateCcw = drawn('restore');
export const Search = drawn('search');
export const Send = drawn('send');
export const Server = drawn('server');
export const Share2 = drawn('shared');
export const Shield = drawn('shield');
export const Square = drawn('square');
export const Sun = drawn('today');
export const Terminal = drawn('terminal');
export const Thermometer = drawn('thermometer');
export const Trash2 = drawn('trash');
export const Usb = drawn('usb');
export const WrapText = drawn('wrap');
export const X = drawn('close');
