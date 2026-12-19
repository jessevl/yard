/**
 * @file PictureCard.tsx
 * @description The app's picture in Settings: a Lucide icon from Frameer's catalogue (searchable) and a tint from Drift's named hues, kept per app on the server and shown wherever the app appears. The default stays the tinted monogram. It saves at once (it is not part of the compose draft). Yard ships no third-party logos, so this is how an app gets a picture of its own.
 * Used by: SettingsTab.
 */
import { useEffect, useState } from 'react';
import { requestErrorMessage, setAppIcon, type App } from '@/api';
import { useAppsStore } from '@/stores/appsStore';
import { Card, CardHeader } from '@/ui/Card';
import { AppIcon, CORAL_BUTTON, OUTLINE_BUTTON } from '@/ui/controls';
import { Dialog } from '@/ui/Dialog';
import { ErrorLine } from '@/ui/Page';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { IconPicker } from '@frameer/components/ui';
import { loadLucideCatalogue } from '@frameer/lib/lucideCatalogue';

/** The hues an app tile may take (the server's list; red reads as an error and coral marks actions). */
const PICTURE_HUES = ['blue', 'purple', 'teal', 'green', 'yellow', 'pink', 'orange', 'gray'] as const;

function PickDialog({ app, onClose, onSave }: { app: App; onClose: () => void; onSave: (glyph: string, hue: string) => Promise<void> }) {
  const [glyph, setGlyph] = useState(app.icon.glyph ?? '');
  const [hue, setHue] = useState(app.icon.hue);
  const [saving, setSaving] = useState(false);
  const mobile = useIsMobile();
  return (
    <Dialog
      title="Choose a picture"
      onClose={onClose}
      size="lg"
      footer={
        <>
          <button type="button" className={OUTLINE_BUTTON} onClick={onClose}>
            Cancel
          </button>
          <button
            type="button"
            className={CORAL_BUTTON}
            disabled={saving || !glyph}
            onClick={() => {
              setSaving(true);
              void onSave(glyph, hue).finally(() => setSaving(false));
            }}
          >
            Use this picture
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3" data-testid="picture-dialog">
        <div className="flex items-center gap-3">
          <AppIcon initials={app.icon.initials} hue={hue} size="lg" app={{ slug: 'x-preview', icon: { glyph: glyph || undefined } }} />
          <fieldset className="grid min-w-0 flex-1 grid-cols-8 gap-1.5 p-1 md:flex md:flex-none md:flex-wrap md:gap-2">
            <legend className="sr-only">Tint</legend>
            {PICTURE_HUES.map((h) => (
              <button
                key={h}
                type="button"
                aria-label={`Tint ${h}`}
                aria-pressed={hue === h}
                onClick={() => setHue(h)}
                className="aspect-square w-full rounded-full md:h-8 md:w-8 border border-[var(--line-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] aria-pressed:ring-2 aria-pressed:ring-[var(--coral)]"
                style={{ background: `var(--hue-${h}-fill)` }}
              />
            ))}
          </fieldset>
        </div>
        <IconPicker selectedIcon={glyph || null} onChange={(name) => setGlyph(name ?? '')} columns={mobile ? 6 : 10} searchPlaceholder="Search icons (camera, film, cloud…)" />
      </div>
    </Dialog>
  );
}

export function PictureCard({ app }: { app: App }) {
  const [open, setOpen] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const recorded = Boolean(app.source);
  // The icon catalogue is a chunk of its own; fetch it as soon as Settings shows this card so the dialog opens drawn.
  useEffect(() => {
    if (recorded) void loadLucideCatalogue();
  }, [recorded]);

  const save = async (glyph: string, hue: string) => {
    try {
      await setAppIcon(app.slug, glyph, hue);
      setProblem(null);
      setOpen(false);
      void useAppsStore.getState().loadApp(app.slug);
      void useAppsStore.getState().loadList();
    } catch (error) {
      setProblem(requestErrorMessage(error, 'Yard could not save the picture.'));
    }
  };

  return (
    <Card label="Picture">
      <CardHeader title="Picture" />
      <div className="flex flex-wrap items-center gap-3">
        <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="lg" app={app} />
        <p className="min-w-0 flex-[1_1_240px] text-[12.5px] text-[var(--ink-2)]">
          {recorded ? 'Pick an icon and a tint for this app. It shows in the list, the tiles, Overview and the search. Without one, Yard draws the app’s letters.' : 'Yard keeps a picture only for apps it deployed or adopted.'}
        </p>
        {recorded ? (
          <>
            <button type="button" className={OUTLINE_BUTTON} onClick={() => setOpen(true)}>
              Choose icon…
            </button>
            {app.icon.glyph ? (
              <button type="button" className={OUTLINE_BUTTON} onClick={() => void save('', '')}>
                Use letters
              </button>
            ) : null}
          </>
        ) : null}
      </div>
      <ErrorLine message={problem} />
      {open ? <PickDialog app={app} onClose={() => setOpen(false)} onSave={save} /> : null}
    </Card>
  );
}
