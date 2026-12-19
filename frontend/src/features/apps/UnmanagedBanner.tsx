/**
 * @file UnmanagedBanner.tsx
 * @description The "Not managed by Yard" section: how many containers Yard didn't start, their list open by default (so Adopt is never hidden; Hide folds it), an Adopt button on each compose project that can be adopted and an Ignore button on each. Ignored ones leave the banner and wait under "Show ignored apps", where Stop ignoring brings them back.
 * Used by: AppsPage.
 */
import { useState } from 'react';
import { useRouter } from '@tanstack/react-router';
import { ignoreApp, requestErrorMessage, unignoreApp, type App, type ContainerForm } from '@/api';
import { blankForm } from '@/lib/composeDraft';
import { prefillNewApp } from '@/stores/composeStore';
import { Box } from '@/icons/chrome';
import { AppLink } from '@frameer/shell/AppLink';
import { useAppsStore } from '@/stores/appsStore';
import { GlyphTile } from '@frameer/components/ui/GlyphTile';
import { AppIcon, OUTLINE_BUTTON } from '@/ui/controls';
import { ErrorLine } from '@/ui/Page';
import { AdoptDialog } from './AdoptDialog';
import { AppStatusWord } from './AppStatusWord';

const NAME_LINK = 'rounded-sm text-[var(--ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]';

/** Ignore and Stop ignoring: the choice is kept by the server; nothing is changed on the host. */
async function setIgnored(app: App, ignore: boolean): Promise<string | null> {
  try {
    await (ignore ? ignoreApp(app.slug) : unignoreApp(app.slug));
    await useAppsStore.getState().loadList();
    return null;
  } catch (error) {
    return requestErrorMessage(error, ignore ? 'Yard could not ignore this app.' : 'Yard could not bring this app back.');
  }
}

/** Opens New app filled from the container's image and published ports; its settings are not readable here, so the person adds those. */
function recreateForm(app: App): ContainerForm {
  const ports = (app.containers[0]?.ports ?? []).filter((p) => p.public).map((p) => ({ host: p.public as number, container: p.private, proto: p.proto === 'udp' ? ('udp' as const) : ('tcp' as const) }));
  return { ...blankForm(), name: app.name, image: app.image, ports };
}

export function UnmanagedBanner({ apps, ignored = [] }: { apps: readonly App[]; ignored?: readonly App[] }) {
  const router = useRouter();
  const [open, setOpen] = useState(true);
  const [adopting, setAdopting] = useState<App | null>(null);
  const [showIgnored, setShowIgnored] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const recreate = (app: App) => {
    prefillNewApp({ name: app.name, form: recreateForm(app) });
    router.history.push('/apps/new?mode=container');
  };
  if (apps.length === 0 && ignored.length === 0) return null;
  const containers = apps.reduce((n, app) => n + app.containers.length, 0);
  const names = apps.map((app) => app.name.toLowerCase());
  const ignoredToggle = ignored.length > 0 ? (
    <button type="button" className="self-start rounded-md text-[12.5px] font-medium text-[var(--coral-ink)] hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]" aria-expanded={showIgnored} onClick={() => setShowIgnored((v) => !v)}>
      {showIgnored ? 'Hide' : 'Show'} {ignored.length} ignored {ignored.length === 1 ? 'app' : 'apps'}
    </button>
  ) : null;
  return (
    <div className="flex flex-col gap-2">
      {apps.length === 0 ? null : (
      <section aria-label="Not started by Yard" className="flex flex-wrap items-center gap-3 rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper-2)] px-4 py-3">
        <GlyphTile size={40}>
          <Box className="h-[18px] w-[18px]" />
        </GlyphTile>
        <div className="flex min-w-0 flex-[1_1_320px] flex-col gap-0.5">
          <b className="text-[13.5px] font-semibold text-[var(--ink)]">{`Not managed by Yard · ${containers} ${containers === 1 ? 'container' : 'containers'}`}</b>
          <span className="text-[12.5px] text-[var(--ink-2)]">{names.join(' and ')}. Adopt them to manage, update and back them up here, or leave them alone.</span>
        </div>
        <button type="button" className={OUTLINE_BUTTON} aria-expanded={open} aria-controls="unmanaged-list" onClick={() => setOpen((v) => !v)}>
          {open ? 'Hide' : 'Show'}
        </button>
      </section>
      )}
      {open && apps.length > 0 ? (
        <ul id="unmanaged-list" aria-label="Containers Yard didn't start" className="flex flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-1">
          {apps.map((app, index) => (
            <li key={app.slug} className={`flex flex-wrap items-center gap-3 py-2.5 text-[13.5px] ${index ? 'border-t border-[var(--line)]' : ''}`}>
              <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" />
              <span className="min-w-0 flex-[1_1_220px]">
                <AppLink href={`/apps/${app.slug}`} className={`${NAME_LINK} font-[550]`}>
                  {app.name}
                </AppLink>
                <span className="block truncate text-xs text-[var(--ink-2)]">
                  {app.adoptable ? `Set up from a file in ${app.workingDir}` : app.kind === 'container' ? 'Started by hand' : 'Set up from a file Yard cannot find'} · {app.image}
                </span>
                {app.adoptable ? null : <span className="block text-xs text-[var(--ink-2)]">Yard can only take over apps set up from a compose file. Recreate it as a new app to manage it here.</span>}
              </span>
              <AppStatusWord app={app} />
              {app.adoptable ? (
                <button type="button" className={`${OUTLINE_BUTTON} h-7`} aria-label={`Adopt ${app.name}`} onClick={() => setAdopting(app)}>
                  Adopt
                </button>
              ) : (
                <button type="button" className={`${OUTLINE_BUTTON} h-7`} aria-label={`Recreate ${app.name} as a new app`} onClick={() => recreate(app)}>
                  Recreate in Yard
                </button>
              )}
              <button type="button" className={`${OUTLINE_BUTTON} h-7`} aria-label={`Ignore ${app.name}`} onClick={() => void setIgnored(app, true).then(setProblem)}>
                Ignore
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      <ErrorLine message={problem} />
      {ignoredToggle}
      {showIgnored ? (
        <ul aria-label="Ignored apps" className="flex flex-col rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)] px-3.5 py-1">
          {ignored.map((app, index) => (
            <li key={app.slug} className={`flex flex-wrap items-center gap-3 py-2.5 text-[13.5px] ${index ? 'border-t border-[var(--line)]' : ''}`}>
              <AppIcon initials={app.icon.initials} hue={app.icon.hue} size="md" muted />
              <span className="min-w-0 flex-[1_1_220px]">
                <span className="block truncate font-[550] text-[var(--ink-2)]">{app.name}</span>
                <span className="block truncate text-xs text-[var(--ink-2)]">{app.image}</span>
              </span>
              <AppStatusWord app={app} />
              <button type="button" className={`${OUTLINE_BUTTON} h-7`} aria-label={`Stop ignoring ${app.name}`} onClick={() => void setIgnored(app, false).then(setProblem)}>
                Stop ignoring
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      {adopting ? (
        <AdoptDialog
          app={adopting}
          onClose={() => setAdopting(null)}
          onAdopted={(slug) => {
            setAdopting(null);
            void useAppsStore.getState().loadList();
            router.history.push(`/apps/${slug}`);
          }}
        />
      ) : null}
    </div>
  );
}
