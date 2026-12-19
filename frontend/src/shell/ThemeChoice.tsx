/**
 * @file ThemeChoice.tsx
 * @description The theme override: System, Light or Dark as one radio group, drawn as Drift's segmented control (the current one on a quiet fill; coral stays for actions).
 * Based on drift@62684fe:frontend/src/app/shell/ToolsPill.tsx (`SectionSwitch`, the segmented look).
 * Used by: the rail's account menu and the phone's More sheet.
 */
import { Monitor, Moon, Sun } from '@/icons/chrome';
import { useSettingsStore, type Theme } from '@/stores/settingsStore';

const CHOICES: readonly { id: Theme; label: string; Icon: typeof Monitor }[] = [
  { id: 'system', label: 'System', Icon: Monitor },
  { id: 'light', label: 'Light', Icon: Sun },
  { id: 'dark', label: 'Dark', Icon: Moon },
];

export function ThemeChoice() {
  const theme = useSettingsStore((s) => s.theme);
  const setTheme = useSettingsStore((s) => s.setTheme);
  return (
    <div role="radiogroup" aria-label="Theme" className="flex h-[var(--toolbar-btn)] items-center gap-0.5 rounded-full border border-[var(--line-2)] p-0.5">
      {CHOICES.map(({ id, label, Icon }) => {
        const on = theme === id;
        return (
          <button
            key={id}
            type="button"
            role="radio"
            aria-checked={on}
            onClick={() => setTheme(id)}
            className={`flex h-full flex-1 items-center justify-center gap-1.5 rounded-full px-2.5 text-[12.5px] font-medium focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:outline-none ${
              on ? 'bg-[var(--paper-3)] font-semibold text-[var(--ink)]' : 'text-[var(--ink-2)] hover:bg-[var(--hover)] hover:text-[var(--ink)]'
            }`}
          >
            <Icon className="h-3.5 w-3.5" aria-hidden="true" />
            {label}
          </button>
        );
      })}
    </div>
  );
}
