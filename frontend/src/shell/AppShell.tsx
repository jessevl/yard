/**
 * @file AppShell.tsx
 * @description The signed-in app, on Frameer's shell parts. On desktop it is Frameer's AppFrame: the Rail on the canvas, then one card that holds the section's docked pane and the stage, with the side panel and one DockedBar over the stage. The pane's heading (the section's name) is AppFrame's `paneHeading`, a row in line with the bar, so while the pane docks the bar's breadcrumb starts below the section; while it floats or is collapsed, and on a screen without a pane, the breadcrumb starts with the section. From 768 to 1100 px, and when the pane is collapsed (⌘\), the pane floats over the stage from the card's left edge (AppFrame's FloatingPane). On phones the rail becomes the PhoneTabBar (More is a node tab), the pane a drawer and the side panel a full-screen sheet, with the PhoneHeader (the docked phone bar: mark or a back chevron, the title, then up to three flat tools) and its large title above the content. A page that throws shows the container off its bay, and `?` opens the keyboard shortcuts sheet. The rail's foot holds the app switcher (the other installed suite apps, from Yard's own list), Terminal and the account. What stays Yard's: the sections, the account button, the stores and the pane wrapper.
 * Based on drift@62684fe:frontend/src/app/AppShell.tsx (Drift's palette, uploads, overlays, focus and sync are left out).
 * Used by: the root layout.
 */
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { Outlet, useLocation, useRouter } from '@tanstack/react-router';
import { ErrorBoundary } from '@frameer/components/common/ErrorBoundary';
import { AppFrame } from '@frameer/shell/AppFrame';
import { AppLink } from '@frameer/shell/AppLink';
import { BarTools, PanelToggle } from '@frameer/shell/BarTools';
import { DockedBar } from '@frameer/shell/DockedBar';
import { MobileDrawer } from '@frameer/shell/MobileDrawer';
import { PhoneHeader, PhoneTool } from '@frameer/shell/PhoneHeader';
import { PhoneTabBar, type PhoneTab } from '@frameer/shell/PhoneTabBar';
import { PillHeader } from '@frameer/shell/PillHeader';
import { Rail, RailLink } from '@frameer/shell/Rail';
import { AppSwitcher } from '@frameer/shell/AppSwitcher';
import { RailFoot } from '@frameer/shell/RailFoot';
import { useSuiteApps, type SuiteLink } from '@frameer/shell/suiteApps';
import { SidePanel } from '@frameer/shell/SidePanel';
import { useStageStore } from '@frameer/shell/stageStore';
import { useIsMobile } from '@frameer/shell/useShellMode';
import { getSuiteSwitcher } from '@/api';
import { ChevronLeft, PanelRight, X } from '@/icons/chrome';
import { LineIcon } from '@/icons/LineIcon';
import { YardMark } from '@/icons/YardMark';
import { usePaper } from '@frameer/lib/paper';
import { useAppShortcuts } from '@/lib/shortcuts';
import { useYardWorking } from '@/lib/useYardWorking';
import { SlippedPicture } from '@/pictures/moments';
import { useUIStore } from '@/stores/uiStore';
import { AccountMenu } from './AccountMenu';
import { MoreTab } from './MoreTab';
import { SectionPane, SectionPaneHeading } from './SectionPane';
import { SECTIONS, crumbsFor, getSection, sectionOfPath, type SectionId } from './sections';
import { CommandPalette } from './palette/CommandPalette';
import { ShortcutsDialog } from './ShortcutsDialog';
import { usePane } from './usePane';

const TERMINAL = { id: 'terminal', label: 'Terminal', line: 'terminal', to: '/host/terminal' } as const;
/** Sections with a tab of their own; the rest are behind More. */
const TAB_SECTIONS: readonly SectionId[] = ['overview', 'apps', 'storage', 'backups'];

/** ⌘\ (Ctrl+\) collapses or restores the docked pane, and opens or closes the floating one. */
function usePaneShortcut(toggle: () => void) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key === '\\') {
        event.preventDefault();
        toggle();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [toggle]);
}

/**
 * The rail section under the pointer the moment it goes down, before the click and the page change: the rail answers at once, and the page's code starts loading. Ends when the path changes (or after a second, if the press was dragged away).
 */
function usePressedSection(): SectionId | null {
  const router = useRouter();
  const { pathname } = useLocation();
  const [press, setPress] = useState<{ id: SectionId; from: string } | null>(null);
  useEffect(() => {
    let timer = 0;
    const onDown = (event: PointerEvent) => {
      if (event.button !== 0 || !(event.target instanceof Element)) return;
      const link = event.target.closest<HTMLAnchorElement>('[data-testid="rail"] nav a[href]');
      const section = link && SECTIONS.find((candidate) => candidate.to === link.getAttribute('href'));
      if (!section) return;
      setPress({ id: section.id, from: router.state.location.pathname });
      void router.preloadRoute({ to: section.to as never }).catch(() => undefined);
      window.clearTimeout(timer);
      timer = window.setTimeout(() => setPress(null), 1000);
    };
    document.addEventListener('pointerdown', onDown, true);
    return () => {
      document.removeEventListener('pointerdown', onDown, true);
      window.clearTimeout(timer);
    };
  }, [router]);
  return press && press.from === pathname ? press.id : null;
}

/** The page in the stage. A page that throws shows the container off its bay instead of a blank stage; moving to another page tries again. */
function StageContent() {
  const { pathname } = useLocation();
  return (
    <ErrorBoundary key={pathname} context="Stage" picture={<SlippedPicture className="mx-auto mb-5 h-[120px] w-[168px]" />}>
      <Outlet />
    </ErrorBoundary>
  );
}

/** The phone's docked bar: the mark (30 px), or a back chevron on a nested page, the title, and the flat tools (browse the section's pane, the details sheet); the large title sits under it. */
function PhoneStageHeader({ onBrowse, browseLabel }: { onBrowse?: () => void; browseLabel: string }) {
  const { pathname } = useLocation();
  const router = useRouter();
  const detail = useStageStore((s) => s.crumb);
  const toggleDetails = useUIStore((s) => s.toggleSidePanel);
  const hasDetails = useStageStore((s) => s.panelTitle !== null);
  const working = useYardWorking();
  const crumbs = crumbsFor(pathname, detail);
  const title = crumbs[crumbs.length - 1]?.label ?? '';
  return (
    <PhoneHeader
      title={title}
      scrollKey={pathname}
      leading={
        <AppLink href="/" aria-label="Yard, go to Overview" className="flex flex-none rounded-[var(--radius-thumb)] focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] focus-visible:outline-none">
          <YardMark size={30} working={working} />
        </AppLink>
      }
      back={crumbs.length > 1 ? { label: 'Back', onClick: () => router.history.back() } : undefined}
      tools={
        <>
          {onBrowse ? (
            <PhoneTool label={browseLabel} onClick={onBrowse}>
              <LineIcon name="list" size={18} inherit />
            </PhoneTool>
          ) : null}
          {hasDetails ? (
            <PhoneTool label="Details" onClick={toggleDetails}>
              <PanelRight className="h-[18px] w-[18px]" aria-hidden="true" />
            </PhoneTool>
          ) : null}
        </>
      }
    />
  );
}

/** The stage. On a phone the header sits above the content; on desktop the docked bar sits over the stage, so the content starts below it and scrolls under it. The current crumb (`stage-title`) names it; `label` names it when there is none (a section's landing while the pane docks, whose breadcrumb is empty). */
function Stage({ children, mobile, label, onBrowse, browseLabel = 'Browse' }: { children: ReactNode; mobile: boolean; label?: string; onBrowse?: () => void; browseLabel?: string }) {
  return (
    <main id="main" tabIndex={-1} aria-labelledby="stage-title" aria-label={label} className={`${mobile ? 'paper-surface ' : ''}relative flex min-h-0 min-w-0 flex-1 flex-col outline-none`}>
      {mobile ? <PhoneStageHeader onBrowse={onBrowse} browseLabel={browseLabel} /> : null}
      <div className={`min-h-0 flex-1 overflow-y-auto ${mobile ? 'pb-[120px]' : 'pt-[var(--bar-height)] [scroll-padding-top:var(--bar-height)]'}`}>{children}</div>
    </main>
  );
}

/** The phone's tabs: the first four sections, then More as a node. */
function tabsFor(activeSection: SectionId, suiteApps: readonly SuiteLink[]): PhoneTab[] {
  return [
    ...TAB_SECTIONS.map((id): PhoneTab => {
      const section = getSection(id);
      return { id, label: section.label, line: section.line, href: section.to };
    }),
    { id: 'more', label: 'More', node: <MoreTab activeSection={activeSection} suiteApps={suiteApps} /> },
  ];
}

/** The desktop top bar: the breadcrumb, the panel toggle while the panel is closed, and over an open panel its half with the hide toggle. While the pane docks, its heading row names the section beside the bar, so the breadcrumb leaves the section out (on a section's landing it is empty). */
function Bar({ paneDocked }: { paneDocked: boolean }) {
  const { pathname } = useLocation();
  const detail = useStageStore((s) => s.crumb);
  const panelOpen = useUIStore((s) => s.sidePanelOpen);
  const toggle = useUIStore((s) => s.toggleSidePanel);
  // A page with nothing to show in the panel has no panel and no toggle.
  const hasDetails = useStageStore((s) => s.panelTitle !== null);
  const crumbs = crumbsFor(pathname, detail);
  return (
    <DockedBar
      crumbs={<PillHeader crumbs={paneDocked ? crumbs.slice(1) : crumbs} bar />}
      trailing={panelOpen || !hasDetails ? null : <BarTools divider={false} panelToggle={<PanelToggle open={false} onToggle={toggle} />} />}
      panel={hasDetails ? { open: panelOpen, toggle: <PanelToggle open onToggle={toggle} /> } : undefined}
    />
  );
}

/** The back arrow of a sub-view in the phone sheet; with none, a marker that CSS (index.css) uses to drop the empty heading row. */
function SheetBack() {
  const back = useStageStore((s) => s.panelBack);
  if (!back) return <span data-sheet-heading-empty="" />;
  return (
    <button type="button" onClick={back} className="inline-flex h-8 items-center gap-1 rounded-full px-2 text-[13.5px] text-[var(--ink-2)] outline-none hover:bg-[var(--hover)] focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]">
      <ChevronLeft className="h-4 w-4" aria-hidden="true" />
      Back
    </button>
  );
}

export function AppShell() {
  const isMobile = useIsMobile();
  usePaper();
  const router = useRouter();
  const go = useCallback((href: string) => router.history.push(href), [router]);
  const shortcuts = useAppShortcuts(go);
  const sheet = (
    <>
      {shortcuts.open ? <ShortcutsDialog onClose={shortcuts.close} /> : null}
      {shortcuts.palette ? <CommandPalette go={go} onClose={() => shortcuts.setPalette(false)} onShortcuts={shortcuts.openSheet} /> : null}
    </>
  );
  const { pathname } = useLocation();
  const section = getSection(sectionOfPath(pathname));
  const hasPane = section.pages.length > 0;
  const pane = usePane();
  const pressed = usePressedSection();
  const working = useYardWorking();
  const suiteApps = useSuiteApps(getSuiteSwitcher);
  usePaneShortcut(pane.toggle);
  const drawerOpen = useUIStore((s) => s.drawerOpen);
  const setDrawerOpen = useUIStore((s) => s.setDrawerOpen);
  const panelOpen = useUIStore((s) => s.sidePanelOpen);
  const setPanelOpen = useUIStore((s) => s.setSidePanelOpen);
  const hasDetails = useStageStore((s) => s.panelTitle !== null);
  const panelTitle = useStageStore((s) => s.panelTitle);
  // The sheet's own close button must do what the panel heading's did: let the page close what it opened (a form, a sub-view).
  const closePanel = useCallback(() => {
    useStageStore.getState().panelClose?.();
    setPanelOpen(false);
  }, [setPanelOpen]);
  // On a phone the sheet draws its own title and close button, so the panel's heading is only the Back arrow of a sub-view; its title is the sheet's.
  const panel = <SidePanel open={panelOpen} enabled={hasDetails} onClose={closePanel} label={panelTitle ?? 'Details'} heading={<SheetBack />} />;

  const skipLink = (
    <a href="#main" className="sr-only z-[400] rounded-full bg-[var(--paper)] px-4 py-2 text-sm text-[var(--ink)] focus:not-sr-only focus:fixed focus:left-4 focus:top-4">
      Skip to content
    </a>
  );

  if (isMobile) {
    return (
      <>
        {skipLink}
        <div className="flex h-dvh flex-col bg-[var(--canvas)]">
          <Stage mobile onBrowse={hasPane ? () => setDrawerOpen(true) : undefined} browseLabel={`Browse ${section.label}`}>
            <StageContent />
          </Stage>
          <PhoneTabBar tabs={tabsFor(section.id, suiteApps)} activeId={section.id} onNavigate={() => setDrawerOpen(false)} />
          <MobileDrawer isOpen={drawerOpen && hasPane} onClose={() => setDrawerOpen(false)} title={section.label} closeIcon={<X className="h-5 w-5" strokeWidth={1.7} aria-hidden="true" />}>
            {/* Following a link in the pane closes the drawer. */}
            <div onClick={(event) => (event.target as HTMLElement).closest('a') && setDrawerOpen(false)}>
              <SectionPane section={section.id} phone />
            </div>
          </MobileDrawer>
        </div>
        {panel}
        {sheet}
      </>
    );
  }

  return (
    <>
      {skipLink}
      <AppFrame
        rail={
          <Rail
            mark={<YardMark size={38} working={working} />}
            markLabel="Yard, go to Overview"
            markHref="/"
            sections={SECTIONS}
            activeId={pressed ?? section.id}
            hover={pane.hover}
            footer={<RailFoot apps={<AppSwitcher current="yard" apps={suiteApps} />} settings={<RailLink section={TERMINAL} />} account={<AccountMenu />} />}
          />
        }
        pane={hasPane ? <SectionPane section={section.id} /> : undefined}
        paneHeading={hasPane ? <SectionPaneHeading section={section.id} /> : undefined}
        paneState={pane}
        paneLabel={section.label}
      >
        <Stage mobile={false} label={section.label}>
          <StageContent />
        </Stage>
        {panel}
        <Bar paneDocked={hasPane && pane.docked} />
      </AppFrame>
      {sheet}
    </>
  );
}
