/**
 * @file AppearancePage.tsx
 * @description Appearance (Host › Yard), from Frameer's settings kit: the theme as the suite's three picture cards (light, dark, match the system), the same choice the account menu offers. It is kept in this browser only, so each person's devices can differ.
 * Used by: the /host/appearance route.
 */
import { ThemeCards } from '@frameer/settings';
import { useSettingsStore } from '@/stores/settingsStore';
import { settingsPage } from '@/shell/settingsPages';
import { SettingsPage } from '@/ui/settings/SettingsPage';

export function AppearancePage() {
  const theme = useSettingsStore((s) => s.theme);
  const setTheme = useSettingsStore((s) => s.setTheme);
  return (
    <SettingsPage page={settingsPage('appearance')} testId="appearance-page">
      <div className="space-y-1.5">
        <ThemeCards value={theme} onChange={setTheme} />
        <p className="px-1 text-[12.5px] text-[var(--ink-2)]">Match the system follows the device’s light or dark setting. The choice is kept in this browser only.</p>
      </div>
    </SettingsPage>
  );
}
