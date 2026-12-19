/**
 * @file AccountMenu.tsx
 * @description Yard's account button for the rail's foot (and the member's bar): Frameer's `RailAccount` with Yard's stores. The button is the person's avatar; the menu holds their name and e-mail, the theme on this device, "Your account" (/account) and Sign out. Yard is the identity provider, so there are no "Signed in with Yard" or "Yard account" rows. On a phone it opens as a bottom sheet (RailAccount follows the window width); the phone's More sheet holds the same content as `AccountMenuBody`.
 * Used by: AppShell (RailFoot), MemberShell and MoreTab.
 */
import { useRouter } from '@tanstack/react-router';
import { RailAccount, RailAccountMenu, type RailAccountProps } from '@frameer/shell/RailAccount';
import { HUE_NAMES, type HueName } from '@frameer/lib/hues';
import { useAuthStore } from '@/stores/authStore';
import { useSettingsStore } from '@/stores/settingsStore';

/** One hue per person, from their id, so they look the same on every screen. */
function personHue(id: string): HueName {
  let h = 0;
  for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return HUE_NAMES[h % HUE_NAMES.length] ?? 'blue';
}

/** The props both the button and the sheet body share. */
function useAccountProps(): Omit<RailAccountProps, 'sheet' | 'tile'> {
  const me = useAuthStore((s) => s.me);
  const signOut = useAuthStore((s) => s.signOut);
  const theme = useSettingsStore((s) => s.theme);
  const setTheme = useSettingsStore((s) => s.setTheme);
  const router = useRouter();
  return {
    person: { name: me?.name || me?.linuxName || 'Account', email: me?.email || undefined, hue: personHue(me?.id ?? '') },
    theme,
    onTheme: setTheme,
    onYourAccount: () => void router.navigate({ to: '/account' }),
    onSignOut: () => void signOut(),
  };
}

export function AccountMenu() {
  return <RailAccount {...useAccountProps()} />;
}

/** The menu content alone, for the phone's More sheet. */
export function AccountMenuBody({ close }: { close: () => void }) {
  return <RailAccountMenu {...useAccountProps()} close={close} />;
}
