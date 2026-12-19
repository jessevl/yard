/**
 * @file JobFlow.tsx
 * @description The From → To body of a backup card: sources on the left (the app's icon or a folder glyph, its name, how it is copied and its size when the storage map knows it), the destinations on the right, each with its own status word, time, what changed, and on a failed one its sentence and "Retry here".
 * Used by: JobCard.
 */
import type {
  App,
  BackupJob,
  Destination,
  JobDestinationStatus,
  StorageMap,
} from "@/api";
import { ChevronRight, Database, Folder, Shield } from "@/icons/chrome";
import { changedText, problemText } from "@/lib/backupText";
import { formatBytes, formatDateTime } from "@/lib/format";
import { AppIcon, OUTLINE_BUTTON } from "@/ui/controls";
import { GlyphTile } from "@frameer/components/ui/GlyphTile";
import { StatusWord, type StatusTone } from "@frameer/components/ui/StatusWord";
import { copyWords, sourceFacts } from "./backupViews";
import { DESTINATION_ICON } from "./destinationKinds";

interface Props {
  job: BackupJob;
  destinations: readonly Destination[];
  apps: readonly App[];
  appNames: Record<string, string>;
  map: StorageMap | null;
  /** Runs the backup again for one destination only. */
  onRetry: (destination: string, name: string) => void;
}

function SourceRow({
  icon,
  name,
  line,
}: {
  icon: React.ReactNode;
  name: string;
  line: string;
}) {
  return (
    <li className="flex min-w-0 items-center gap-3">
      {icon}
      {/* The facts sit under the name, so a narrow card (the restore sheet open) wraps a name instead of cutting it. */}
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="text-[13.5px] font-[650] text-[var(--ink)] [overflow-wrap:anywhere]">
          {name}
        </span>
        <span className="text-[12.5px] tabular-nums text-[var(--ink-2)] [overflow-wrap:anywhere]">
          {line}
        </span>
      </span>
    </li>
  );
}

function Sources({
  job,
  apps,
  appNames,
  map,
}: Pick<Props, "job" | "apps" | "appNames" | "map">) {
  const line = (...parts: (string | null)[]) =>
    parts.filter(Boolean).join(" · ");
  return (
    <ul className="flex min-w-0 flex-col gap-3">
      {job.sources.apps.map((source) => {
        const app = apps.find((a) => a.slug === source.slug);
        const facts = sourceFacts(map, "app", source.slug);
        return (
          <SourceRow
            key={`app:${source.slug}`}
            icon={
              app?.icon ? (
                <AppIcon
                  initials={app.icon.initials}
                  hue={app.icon.hue}
                  size="md"
                  app={app}
                />
              ) : (
                <GlyphTile size={30}>
                  <Database className="h-4 w-4" />
                </GlyphTile>
              )
            }
            name={appNames[source.slug] ?? source.slug}
            line={line(
              copyWords(source.consistency),
              facts.bytes !== null ? formatBytes(facts.bytes) : null,
            )}
          />
        );
      })}
      {job.sources.folders.map((folder) => {
        const facts = sourceFacts(map, "folder", folder);
        return (
          <SourceRow
            key={`folder:${folder}`}
            icon={
              <GlyphTile size={30}>
                <Folder className="h-4 w-4" />
              </GlyphTile>
            }
            name={folder.split("/").filter(Boolean).pop() ?? folder}
            line={line(
              folder,
              facts.bytes !== null ? formatBytes(facts.bytes) : null,
            )}
          />
        );
      })}
      {job.sources.settings ? (
        <SourceRow
          icon={
            <GlyphTile size={30}>
              <Shield className="h-4 w-4" />
            </GlyphTile>
          }
          name="Yard and host settings"
          line="always copied"
        />
      ) : null}
      {job.sources.apps.length + job.sources.folders.length === 0 &&
      !job.sources.settings ? (
        <li className="text-[13px] text-[var(--ink-2)]">Nothing chosen</li>
      ) : null}
    </ul>
  );
}

function placeWord(d: JobDestinationStatus): {
  tone: StatusTone;
  label: string;
} {
  if (d.waiting) return { tone: "quiet", label: "Waiting for the disk" };
  switch (d.last?.status) {
    case "succeeded":
      return { tone: "ok", label: "Done" };
    case "warning":
      return { tone: "warn", label: "Finished with problems" };
    case "failed":
      return { tone: "bad", label: "Failed" };
    case "running":
      return { tone: "quiet", label: "Running" };
    case "cancelled":
      return { tone: "quiet", label: "Stopped" };
    default:
      return { tone: "quiet", label: "Not run yet" };
  }
}

function Place({
  job,
  d,
  destination,
  onRetry,
}: {
  job: BackupJob;
  d: JobDestinationStatus;
  destination: Destination | undefined;
  onRetry: Props["onRetry"];
}) {
  const Icon = DESTINATION_ICON[destination?.kind ?? "local"];
  const word = placeWord(d);
  const last = d.last;
  const failed = last?.status === "failed" || last?.status === "warning";
  const changed = last ? changedText(last) : "";
  // A status word never wraps, so the failed place's last copy goes on its own line instead of being cut at the card's edge.
  const detail = failed
    ? `${word.label} ${formatDateTime(last.startedAt)}`
    : [word.label, changed].filter(Boolean).join(" · ");
  const lastCopy = failed
    ? d.lastSuccess
      ? `Last copy ${formatDateTime(d.lastSuccess.finishedAt || d.lastSuccess.startedAt)}`
      : "No copy yet"
    : "";
  // Retrying one place only makes sense beside a good one; on every place failing the backup's own Retry does the job.
  const alone = job.status.destinations.every(
    (x) => x.last?.status === "failed" || x.last?.status === "warning",
  );
  return (
    <li className="flex min-w-0 flex-col gap-1.5 border-t border-[var(--line)] pt-3 first:border-t-0 first:pt-0">
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
        <GlyphTile size={30}>
          <Icon className="h-4 w-4" />
        </GlyphTile>
        <span className="min-w-[7rem] flex-1 text-[13.5px] font-[650] text-[var(--ink)] [overflow-wrap:anywhere]">
          {d.name}
        </span>
        {last && !failed && last.startedAt ? (
          <time
            dateTime={last.startedAt}
            className="flex-shrink-0 text-[12.5px] tabular-nums text-[var(--ink-2)]"
          >
            {formatDateTime(last.startedAt)}
          </time>
        ) : null}
        {failed && !alone ? (
          <button
            type="button"
            className={`${OUTLINE_BUTTON} h-7`}
            onClick={() => onRetry(d.destination, d.name)}
            aria-label={`Retry ${job.name} for ${d.name} only`}
          >
            Retry here
          </button>
        ) : null}
      </div>
      <div className="pl-[42px]">
        <StatusWord tone={word.tone}>{detail}</StatusWord>
        {lastCopy ? (
          <p className="mt-0.5 text-[12.5px] tabular-nums text-[var(--ink-2)]">
            {lastCopy}
          </p>
        ) : null}
        {failed ? (
          <p
            className="mt-1 text-[12.5px]"
            style={{ color: "var(--hue-red-ink)" }}
          >
            {problemText(last, last.status === "failed" ? "failed" : "warning")}
          </p>
        ) : null}
      </div>
    </li>
  );
}

export function JobFlow({
  job,
  destinations,
  apps,
  appNames,
  map,
  onRetry,
}: Props) {
  return (
    // A container query, not the window's width: with the restore sheet open the card is narrow at any window size, and From and To then stack.
    <div className="@container bg-[var(--paper-2)]">
      <div className="grid gap-x-6 gap-y-5 px-5 py-4 @xl:grid-cols-[minmax(0,1fr)_28px_minmax(0,1fr)]">
        <section
          aria-label={`From, ${job.name}`}
          className="flex min-w-0 flex-col gap-3"
        >
          <h4 className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">
            From
          </h4>
          <Sources job={job} apps={apps} appNames={appNames} map={map} />
        </section>
        <span
          className="hidden items-center justify-center self-center text-[var(--ink-3)] @xl:flex"
          aria-hidden="true"
        >
          <ChevronRight className="h-5 w-5" />
        </span>
        <section
          aria-label={`To, ${job.name}`}
          className="flex min-w-0 flex-col gap-3"
        >
          <h4 className="text-[11px] font-semibold uppercase tracking-[0.08em] text-[var(--ink-2)]">
            To
          </h4>
          <ul className="flex min-w-0 flex-col gap-3">
            {job.status.destinations.map((d) => (
              <Place
                key={d.destination}
                job={job}
                d={d}
                destination={destinations.find((x) => x.id === d.destination)}
                onRetry={onRetry}
              />
            ))}
            {job.status.destinations.length === 0 ? (
              <li className="text-[13px] text-[var(--ink-2)]">
                No destination
              </li>
            ) : null}
          </ul>
        </section>
      </div>
    </div>
  );
}
