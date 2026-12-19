/**
 * @file ThemeInitializer.tsx
 * @description Applies the theme preference (follow the system, light or dark) to the page. Frameer's ThemeInitializer does the work; this adapter supplies the preference from the settings store.
 * Based on drift@62684fe:frontend/src/app/ThemeInitializer.tsx (Yard has no density setting).
 * Used by: the root layout.
 */
import { ThemeInitializer as FrameerThemeInitializer } from '@frameer/components';
import { useSettingsStore } from '@/stores/settingsStore';

export function ThemeInitializer() {
  const theme = useSettingsStore((s) => s.theme);
  return <FrameerThemeInitializer theme={theme} />;
}
