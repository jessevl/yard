/**
 * @file Table.tsx
 * @description Tables: grid rows of at least 52 px between hairlines, a 38 px header row on paper-2 in the kicker style, a hover tint, and a horizontal scroll inside the frame when the window is narrower than the columns. ARIA table roles keep it a table for screen readers; links inside rows carry the keyboard.
 * Clickable rows (the standing rule: every row opens a side panel with its details and actions): give `Row` an `onOpen` and its `NameCell` the same `onOpen`. The name becomes a real button (the keyboard and screen reader way in), a click anywhere else on the row opens too, and clicks on other buttons, links or fields inside the row (such as a `RowMenu`) do not.
 * Used by: the Overview's Apps card, Apps, App detail, People and the Docker pages.
 *
 * Example:
 *   <Row selected={id === open} onOpen={() => select(id)}>
 *     <NameCell title={name} meta={image} onOpen={() => select(id)} />
 *     <Cell><RowMenu label={`${name} actions`} items={[{ label: 'Open', onSelect: () => select(id) }]} /></Cell>
 *   </Row>
 */
import {
  Children,
  cloneElement,
  createContext,
  isValidElement,
  useContext,
  type CSSProperties,
  type ReactElement,
  type ReactNode,
} from "react";

export type ColumnAlign = "left" | "right";

/** What a Row needs from its Table: the headers (a phone shows them beside each value) and whether rows stack on a phone. */
const TableContext = createContext<{
  headers: readonly string[];
  stack: boolean;
}>({ headers: [], stack: false });

interface TableProps {
  /** The CSS grid columns, shared by every row. */
  columns: string;
  headers: readonly string[];
  /** Per column, `right` aligns the header (and, with `Cell align="right"`, the cells) for numbers and sizes. Omitted columns stay left. */
  align?: readonly (ColumnAlign | undefined)[];
  label: string;
  /** Below this the frame scrolls sideways on a tablet and desktop window; on a phone the rows stack (name and actions on top, each other value under them with its header) unless this is 0, for tables that draw their own phone layout. */
  minWidth?: number;
  /** `framed` draws the table's own border; cards leave it out. */
  framed?: boolean;
  children: ReactNode;
  testId?: string;
  /** Sortable columns: per column the key a click sorts by (undefined: not sortable), the current order and the click handler. The header becomes a button and the column says `aria-sort`. */
  sort?: {
    keys: readonly (string | undefined)[];
    current: string;
    dir: "asc" | "desc";
    onSort: (key: string) => void;
  };
  /** Replaces a column's header content (a select-all box); the caller labels it. */
  headerCells?: Readonly<Record<number, ReactNode>>;
  /** Keeps the header row for screen readers only: a one-column list on a phone needs no heading line. */
  hideHeader?: boolean;
}

export function Table({
  columns,
  headers,
  align,
  label,
  minWidth = 520,
  framed = false,
  children,
  testId,
  sort,
  headerCells,
  hideHeader = false,
}: TableProps) {
  const stack = minWidth > 0;
  const style = { "--cols": columns, minWidth } as CSSProperties;
  return (
    <TableContext.Provider value={{ headers, stack }}>
      <div
        className={`overflow-x-auto ${framed ? "rounded-[var(--radius-list)] border border-[var(--line)] bg-[var(--paper)]" : ""}`}
        data-testid={testId}
      >
        <div
          role="table"
          aria-label={label}
          style={style}
          className={stack ? "max-md:!min-w-0" : ""}
        >
          <div
            role="row"
            className={`${hideHeader ? "sr-only " : ""}${stack ? "max-md:sr-only " : ""}grid min-h-[38px] items-center gap-3 bg-[var(--paper-2)] px-3.5 text-[11px] font-semibold uppercase tracking-[0.06em] text-[var(--ink-2)] [grid-template-columns:var(--cols)]`}
          >
            {headers.map((header, index) => {
              const key = sort?.keys[index];
              const on = key !== undefined && key === sort?.current;
              const right = align?.[index] === "right";
              return (
                <span
                  role="columnheader"
                  key={`${header}-${index}`}
                  aria-sort={
                    key === undefined
                      ? undefined
                      : on
                        ? sort?.dir === "asc"
                          ? "ascending"
                          : "descending"
                        : "none"
                  }
                  className={`truncate ${right ? "text-right" : ""}`}
                >
                  {headerCells?.[index] ??
                    (key !== undefined ? (
                      <button
                        type="button"
                        onClick={() => sort?.onSort(key)}
                        className={`inline-flex max-w-full items-center gap-1 rounded-sm uppercase tracking-[0.06em] hover:text-[var(--ink)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)] ${on ? "text-[var(--ink)]" : ""}`}
                      >
                        <span className="truncate">{header}</span>
                        <span
                          aria-hidden="true"
                          className={`w-2.5 text-[10px] ${on ? "" : "opacity-0"}`}
                        >
                          {sort?.dir === "asc" ? "▲" : "▼"}
                        </span>
                      </button>
                    ) : header ? (
                      header
                    ) : (
                      <span className="sr-only">Actions</span>
                    ))}
                </span>
              );
            })}
          </div>
          <div role="rowgroup">{children}</div>
        </div>
      </div>
    </TableContext.Provider>
  );
}

const INTERACTIVE =
  'button, a, input, select, textarea, label, [role="menu"], [role="menuitem"]';

interface RowProps {
  children: ReactNode;
  muted?: boolean;
  selected?: boolean;
  testId?: string;
  /** Makes the row clickable (see the header); pair it with the NameCell's `onOpen`. */
  onOpen?: () => void;
}

type Labelled = ReactElement<{ label?: string; className?: string }>;

export function Row({
  children,
  muted = false,
  selected = false,
  testId,
  onOpen,
}: RowProps) {
  const { headers, stack } = useContext(TableContext);
  let column = 0;
  const cells = stack
    ? Children.map(children, (child) => {
        if (!isValidElement(child)) return child;
        const index = column++;
        if (child.type !== Cell && child.type !== NameCell) return child;
        const label = index === 0 ? undefined : headers[index];
        // A column without a header holds the row's actions: they sit at the end of the name's line.
        const actions = index > 0 && !label && child.type === Cell;
        const extra = actions
          ? {
              className: `${(child as Labelled).props.className ?? ""} max-md:order-[-1]`,
            }
          : {};
        return cloneElement(child as Labelled, { label, ...extra });
      })
    : children;
  return (
    <div
      role="row"
      aria-current={selected ? true : undefined}
      data-testid={testId}
      onClick={
        onOpen
          ? (event) => {
              if (
                event.target instanceof Element &&
                event.target.closest(INTERACTIVE)
              )
                return;
              onOpen();
            }
          : undefined
      }
      className={`grid min-h-[52px] items-center gap-3 border-t border-[var(--line)] px-3.5 py-1.5 text-[13.5px] [grid-template-columns:var(--cols)] ${stack ? "max-md:flex max-md:flex-wrap max-md:items-center max-md:gap-x-4 max-md:gap-y-1 max-md:py-2.5 max-md:[&>:first-child]:order-[-2] max-md:[&>:first-child]:flex-[1_1_calc(100%_-_3.5rem)]" : ""} ${onOpen ? "cursor-pointer" : ""} ${selected ? "bg-[var(--coral-soft)]" : "hover:bg-[var(--hover)]"} ${muted ? "text-[var(--ink-2)]" : "text-[var(--ink)]"}`}
    >
      {cells}
    </div>
  );
}

/** On a phone a stacked row shows each value under the name with its header in front (CSS reads data-label, so the cell's text stays its own). */
const PHONE_LABEL =
  "max-md:before:mr-1.5 max-md:before:text-[11px] max-md:before:font-semibold max-md:before:uppercase max-md:before:tracking-[0.06em] max-md:before:text-[var(--ink-2)] max-md:before:content-[attr(data-label)]";

export function Cell({
  children,
  className = "",
  align = "left",
  label,
}: {
  children?: ReactNode;
  className?: string;
  align?: ColumnAlign;
  label?: string;
}) {
  return (
    <span
      role="cell"
      data-label={label || undefined}
      className={`min-w-0 ${align === "right" ? "text-right" : ""} ${label ? PHONE_LABEL : ""} ${className}`}
    >
      {children}
    </span>
  );
}

/** A name with a quiet line under it (`.nm`). With `onOpen` the name is a button that opens the row's panel. */
export function NameCell({
  icon,
  title,
  meta,
  mono = false,
  onOpen,
  label,
}: {
  icon?: ReactNode;
  title: ReactNode;
  meta?: ReactNode;
  mono?: boolean;
  onOpen?: () => void;
  label?: string;
}) {
  return (
    <span
      role="cell"
      data-label={label || undefined}
      className="flex min-w-0 items-center gap-[11px]"
    >
      {icon}
      <span className="min-w-0">
        <span className="block truncate font-[550]">
          {onOpen ? (
            <button
              type="button"
              onClick={onOpen}
              className="max-w-full truncate rounded-sm text-left hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--coral-line)]"
            >
              {title}
            </button>
          ) : (
            title
          )}
        </span>
        {meta ? (
          <span
            className={`block truncate text-xs font-normal text-[var(--ink-2)] ${mono ? "font-mono text-[11.5px]" : ""}`}
          >
            {meta}
          </span>
        ) : null}
      </span>
    </span>
  );
}
