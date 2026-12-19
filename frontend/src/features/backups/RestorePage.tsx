/**
 * @file RestorePage.tsx
 * @description Restore (pane entry "Restore"): restore from a backup, or straight from a destination without going through a backup, which is what is needed after a backup was deleted or on a new box. Each row opens the restore panel (?open=job:<id> or dest:<id>); a destination offers whatever its restore points hold. Reading a restore point changes nothing; restoring asks for its own confirmation in the panel.
 * Used by: the /backups/restore route.
 */
import { useEffect, useMemo, type ReactNode } from "react";
import type { BackupJob, Destination } from "@/api";
import {
  checkText,
  destinationsText,
  optionOfSource,
  reachStatus,
  restorePointsOf,
  sourcesText,
  type SourceOption,
} from "@/lib/backupText";
import { formatBytes } from "@/lib/format";
import { useIsMobile } from "@frameer/shell/useShellMode";
import { useSelectedRow } from "@/lib/useSelectedRow";
import { useTopic } from "@/lib/useTopic";
import { PanelContent } from "@frameer/shell/StageParts";
import { useAppsStore } from "@/stores/appsStore";
import { useBackupsStore, type BackupEvent } from "@/stores/backupsStore";
import { useRestoreStore } from "@/stores/restoreStore";
import { Card, CardHeader } from "@/ui/Card";
import { ErrorLine, Page, PageHeader } from "@/ui/Page";
import { PanelNote } from "@/ui/Property";
import { RowMenu } from "@/ui/RowMenu";
import { StatusChip } from "@/ui/StatusChip";
import { Cell, NameCell, Row, Table } from "@/ui/Table";
import { RestorePanel } from "./RestorePanel";
import { ChevronRight } from "@/icons/chrome";

/** A phone's restore list: one roomy tappable card per row, everything written out (a table would clip it). */
function StackedRow({
  testId,
  title,
  lines,
  aside,
  selected,
  label,
  onOpen,
}: {
  testId: string;
  title: string;
  lines: ReactNode[];
  aside?: ReactNode;
  selected: boolean;
  label: string;
  onOpen: () => void;
}) {
  return (
    <li className="list-none" data-testid={testId}>
      <button
        type="button"
        aria-label={label}
        aria-pressed={selected}
        onClick={onOpen}
        className={`flex min-h-16 w-full items-center gap-3 rounded-[var(--radius-list)] border px-4 py-3.5 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${selected ? "border-[var(--coral-line)] bg-[var(--coral-soft)]" : "border-[var(--line)] bg-[var(--paper)]"}`}
      >
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="text-[15px] font-[650] text-[var(--ink)]">
            {title}
          </span>
          {lines.map((line, i) => (
            <span
              key={i}
              className="break-words text-[13px] text-[var(--ink-2)] [overflow-wrap:anywhere]"
            >
              {line}
            </span>
          ))}
        </span>
        {aside}
        <ChevronRight
          className="h-4 w-4 flex-shrink-0 text-[var(--ink-3)]"
          aria-hidden="true"
        />
      </button>
    </li>
  );
}

/** Restoring from a destination: the sources are whatever its restore points say they hold, whichever backup wrote them. */
function DestinationRestore({
  destination,
  appNames,
}: {
  destination: Destination;
  appNames: Record<string, string>;
}) {
  const held = useRestoreStore((s) =>
    s.heldFor === destination.id ? s.held : null,
  );
  useEffect(() => {
    if (destination.available)
      void useRestoreStore.getState().loadHeld(destination.id);
  }, [destination.id, destination.available]);
  const options = useMemo<SourceOption[]>(
    () =>
      [...new Set((held ?? []).map((p) => p.source).filter(Boolean))]
        .sort()
        .map((value) => optionOfSource(value, appNames)),
    [held, appNames],
  );

  if (!destination.available) {
    return (
      <div className="p-[18px]">
        <PanelNote>
          {destination.name} cannot be reached right now
          {destination.reason ? `: ${destination.reason}` : "."}{" "}
          {destination.kind === "usb" ? "Plug it in to restore from it." : ""}
        </PanelNote>
      </div>
    );
  }
  if (held === null)
    return (
      <div className="p-[18px]">
        <PanelNote>Reading what {destination.name} holds…</PanelNote>
      </div>
    );
  if (options.length === 0)
    return (
      <div className="p-[18px]">
        <PanelNote>
          Nothing has been backed up to {destination.name} yet.
        </PanelNote>
      </div>
    );
  return (
    <RestorePanel
      key={destination.id}
      destinations={[destination]}
      appNames={appNames}
      options={options}
    />
  );
}

export function RestorePage() {
  const overview = useBackupsStore((s) => s.overview);
  const error = useBackupsStore((s) => s.error);
  const apps = useAppsStore((s) => s.list?.apps);
  const { id: open, select } = useSelectedRow();
  const mobile = useIsMobile();

  useEffect(() => {
    void useBackupsStore.getState().load();
    void useAppsStore.getState().loadList();
  }, []);
  useTopic<BackupEvent>("backups", (event) =>
    useBackupsStore.getState().applyEvent(event),
  );

  const appNames = useMemo(
    () => Object.fromEntries((apps ?? []).map((a) => [a.slug, a.name])),
    [apps],
  );
  const destinations = overview?.destinations ?? [];
  const jobs = overview?.jobs ?? [];
  const jobKey = (job: BackupJob) => `job:${job.id}`;
  const destKey = (d: Destination) => `dest:${d.id}`;
  const openJob = jobs.find((job) => jobKey(job) === open);
  const openDestination = destinations.find((d) => destKey(d) === open);
  // With a panel open the list is narrow: only the name, the state and the menu stay in the table; the rest is in the panel.
  const narrow = Boolean(openJob || openDestination);

  return (
    <Page testId="restore-page">
      <PageHeader
        title="Restore"
        sub="Bring back an app, a folder or Yard’s settings. Reading a restore point changes nothing."
      />
      <ErrorLine message={error} />
      {overview && destinations.length === 0 ? (
        <p className="text-[13px] text-[var(--ink-2)]">
          There is nothing to restore from yet: no destination is set up.
        </p>
      ) : null}

      {jobs.length > 0 ? (
        <Card label="From a backup">
          <CardHeader
            title="From a backup"
            meta="What a backup covers, from its restore points"
          />
          {mobile ? (
            <ul className="m-0 flex list-none flex-col gap-2.5 p-0">
              {jobs.map((job) => (
                <StackedRow
                  key={job.id}
                  testId={`restore-job-${job.id}`}
                  title={job.name}
                  lines={[
                    `Covers ${sourcesText(job.sources, appNames)}`,
                    `To ${destinationsText(job, destinations)}`,
                    `${restorePointsOf(job)} restore points`,
                  ]}
                  selected={open === jobKey(job)}
                  label={`Restore ${job.name}`}
                  onOpen={() => select(jobKey(job))}
                />
              ))}
            </ul>
          ) : (
            <Table
              key={String(narrow)}
              columns={
                narrow
                  ? "minmax(0,1fr) 110px 44px"
                  : "minmax(160px,1.2fr) minmax(0,2fr) 120px 44px"
              }
              headers={
                narrow
                  ? ["Backup", "Restore points", ""]
                  : ["Backup", "Covers", "Restore points", ""]
              }
              label="Backups to restore from"
              minWidth={narrow ? 0 : 560}
            >
              {jobs.map((job) => (
                <Row
                  key={job.id}
                  selected={open === jobKey(job)}
                  onOpen={() => select(jobKey(job))}
                  testId={`restore-job-${job.id}`}
                >
                  <NameCell
                    title={job.name}
                    meta={`to ${destinationsText(job, destinations)}`}
                    onOpen={() => select(jobKey(job))}
                  />
                  {narrow ? null : (
                    <Cell className="truncate text-[var(--ink-2)]">
                      {sourcesText(job.sources, appNames)}
                    </Cell>
                  )}
                  <Cell>{restorePointsOf(job)}</Cell>
                  <Cell>
                    <RowMenu
                      label={`${job.name} actions`}
                      items={[
                        {
                          label: "Restore…",
                          onSelect: () => select(jobKey(job)),
                        },
                      ]}
                    />
                  </Cell>
                </Row>
              ))}
            </Table>
          )}
        </Card>
      ) : null}

      {destinations.length > 0 ? (
        <Card label="From a destination">
          <CardHeader
            title="From a destination"
            meta="Everything stored there, even from a backup that is gone"
          />
          {mobile ? (
            <ul className="m-0 flex list-none flex-col gap-2.5 p-0">
              {destinations.map((d) => (
                <StackedRow
                  key={d.id}
                  testId={`restore-dest-${d.id}`}
                  title={d.name}
                  lines={[
                    d.address,
                    d.usage
                      ? `${formatBytes(d.usage.bytes)} stored · ${d.usage.snapshots} restore points`
                      : "Nothing stored yet",
                    checkText(d),
                  ]}
                  aside={<StatusChip status={reachStatus(d)} />}
                  selected={open === destKey(d)}
                  label={`Restore from ${d.name}`}
                  onOpen={() => select(destKey(d))}
                />
              ))}
            </ul>
          ) : (
            <Table
              key={String(narrow)}
              columns={
                narrow
                  ? "minmax(0,1fr) 118px 44px"
                  : "minmax(150px,1.1fr) 120px 100px minmax(130px,1.2fr) 44px"
              }
              headers={
                narrow
                  ? ["Destination", "Reach", ""]
                  : ["Destination", "Reach", "Stored", "Last check", ""]
              }
              label="Destinations to restore from"
              minWidth={narrow ? 0 : 600}
            >
              {destinations.map((d) => (
                <Row
                  key={d.id}
                  selected={open === destKey(d)}
                  onOpen={() => select(destKey(d))}
                  testId={`restore-dest-${d.id}`}
                >
                  <NameCell
                    title={d.name}
                    meta={d.address}
                    onOpen={() => select(destKey(d))}
                  />
                  <Cell>
                    <StatusChip status={reachStatus(d)} />
                  </Cell>
                  {narrow ? null : (
                    <Cell>
                      {d.usage
                        ? `${formatBytes(d.usage.bytes)} · ${d.usage.snapshots}`
                        : "Nothing yet"}
                    </Cell>
                  )}
                  {narrow ? null : (
                    <Cell className="text-[13px] leading-snug text-[var(--ink-2)]">
                      {checkText(d)
                        .replace("last integrity check ", "Checked ")
                        .replace(/^not checked yet/, "Not checked yet")}
                    </Cell>
                  )}
                  <Cell>
                    <RowMenu
                      label={`${d.name} actions`}
                      items={[
                        {
                          label: "Restore from here…",
                          onSelect: () => select(destKey(d)),
                        },
                      ]}
                    />
                  </Cell>
                </Row>
              ))}
            </Table>
          )}
        </Card>
      ) : null}

      {openJob ? (
        <PanelContent title={`Restore · ${openJob.name}`} wide>
          <RestorePanel
            key={openJob.id}
            job={openJob}
            jobs={jobs}
            destinations={destinations}
            appNames={appNames}
          />
        </PanelContent>
      ) : null}
      {openDestination ? (
        <PanelContent title={`Restore from ${openDestination.name}`} wide>
          <DestinationRestore
            key={openDestination.id}
            destination={openDestination}
            appNames={appNames}
          />
        </PanelContent>
      ) : null}
    </Page>
  );
}
