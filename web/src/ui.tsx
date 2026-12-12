import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import type { Category, Priority, StatusRef, TicketScope, UserRef } from "./api";

/**
 * Publishes an element's height as a CSS variable on the page, so what is pinned
 * below it and the scroll boxes can account for it. Returns a callback ref: the
 * element may mount later than the component that asks (the top bar waits for
 * sign-in), and the measuring starts whenever it does.
 */
export function usePinHeight(name: "--topbar-h" | "--head-h" | "--bar-h") {
  const [el, setEl] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (!el) return;
    const root = document.documentElement.style;
    const set = () => root.setProperty(name, `${el.offsetHeight}px`);
    set();
    const watch = new ResizeObserver(set);
    watch.observe(el);
    return () => {
      watch.disconnect();
      root.setProperty(name, "0px");
    };
  }, [el, name]);
  return setEl;
}

/**
 * Sizes an element to fill the rest of the window below where it starts on the
 * page, so the page itself does not scroll and the element's own parts do. Not
 * applied on narrow screens, where the page flows normally.
 */
export function useFillWindow<T extends HTMLElement>(minPx = 320, bottomPx = 24) {
  const [el, setEl] = useState<T | null>(null);
  useLayoutEffect(() => {
    if (!el) return;
    const fit = () => {
      if (window.innerWidth <= 800) {
        el.style.height = "";
        return;
      }
      const top = el.getBoundingClientRect().top + window.scrollY;
      el.style.height = `${Math.max(minPx, window.innerHeight - top - bottomPx)}px`;
    };
    fit();
    const watch = new ResizeObserver(fit);
    watch.observe(document.body);
    window.addEventListener("resize", fit);
    return () => {
      watch.disconnect();
      window.removeEventListener("resize", fit);
      el.style.height = "";
    };
  }, [el, minPx, bottomPx]);
  return setEl;
}

/**
 * Keeps its children in view while the page scrolls. "head" pins under the top
 * bar (a page title); "bar" pins under that (filters, tabs).
 */
export function Pin({ level, children }: { level: "head" | "bar"; children: ReactNode }) {
  const ref = usePinHeight(level === "head" ? "--head-h" : "--bar-h");
  return <div ref={ref} className={`pin pin-${level}`}>{children}</div>;
}

export const errorMessage = (e: unknown) => (e instanceof Error ? e.message : "Something went wrong");

export function ErrorNote({ error }: { error: string | null }) {
  return error ? (
    <p role="alert" className="error">
      {error}
    </p>
  ) : null;
}

export function StatusBadge({ status }: { status: StatusRef }) {
  return <span className={`badge cat-${status.category satisfies Category}`}>{status.name}</span>;
}

const PRIORITY_MARK: Record<Priority, string> = { lowest: "⇣", low: "↓", medium: "→", high: "↑", highest: "⇡" };

export function PriorityMark({ priority }: { priority: Priority }) {
  return (
    <span className={`priority p-${priority}`} title={`${priority} priority`}>
      <span aria-hidden="true">{PRIORITY_MARK[priority]}</span>
      <span className="sr-only">{priority}</span>
    </span>
  );
}

export function fmtTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
    </label>
  );
}

export interface Loaded<T> {
  data: T | null;
  error: string | null;
  loading: boolean;
  reload: () => void;
}

/** Runs load() on mount and whenever deps change. */
export function useLoad<T>(load: () => Promise<T>, deps: unknown[]): Loaded<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [tick, setTick] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    load().then(
      (d) => {
        if (!cancelled) {
          setData(d);
          setError(null);
          setLoading(false);
        }
      },
      (e) => {
        if (!cancelled) {
          setError(errorMessage(e));
          setLoading(false);
        }
      },
    );
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);

  const reload = useCallback(() => setTick((t) => t + 1), []);
  return { data, error, loading, reload };
}

export interface TabSpec {
  id: string;
  label: string;
  panel: ReactNode;
}

/**
 * Accessible tab set (WAI-ARIA tabs pattern). The first tab is selected by
 * default; every panel stays mounted so unsaved input survives a tab switch.
 */
export function Tabs({
  label, tabs, pinned = false, lead,
}: { label: string; tabs: TabSpec[]; pinned?: boolean; lead?: ReactNode }) {
  const fill = useFillWindow<HTMLDivElement>();
  const [selected, setSelected] = useState(tabs[0]?.id);
  const base = useId();
  const refs = useRef<Record<string, HTMLButtonElement | null>>({});

  function onKeyDown(e: KeyboardEvent, index: number) {
    const last = tabs.length - 1;
    const next =
      e.key === "ArrowRight" ? (index + 1) % tabs.length
      : e.key === "ArrowLeft" ? (index - 1 + tabs.length) % tabs.length
      : e.key === "Home" ? 0
      : e.key === "End" ? last
      : null;
    if (next === null) return;
    e.preventDefault();
    const id = tabs[next].id;
    setSelected(id);
    refs.current[id]?.focus();
  }

  const list = (
    <div role="tablist" aria-label={label} className="tablist">
        {tabs.map((t, i) => (
          <button
            key={t.id}
            ref={(el) => {
              refs.current[t.id] = el;
            }}
            role="tab"
            type="button"
            id={`${base}-tab-${t.id}`}
            aria-selected={selected === t.id}
            aria-controls={`${base}-panel-${t.id}`}
            tabIndex={selected === t.id ? 0 : -1}
            className="tab"
            onClick={() => setSelected(t.id)}
            onKeyDown={(e) => onKeyDown(e, i)}
          >
            {t.label}
          </button>
        ))}
      </div>
  );
  return (
    <div className="tabs">
      {pinned ? <Pin level="bar">{lead}{list}</Pin> : <>{lead}{list}</>}
      <div ref={pinned ? fill : undefined} className={pinned ? "tab-scroll" : undefined}>
      {tabs.map((t) => (
        <div
          key={t.id}
          role="tabpanel"
          id={`${base}-panel-${t.id}`}
          aria-labelledby={`${base}-tab-${t.id}`}
          hidden={selected !== t.id}
          className="tabpanel"
        >
          {t.panel}
        </div>
      ))}
      </div>
    </div>
  );
}

/** Initials in a coloured circle; the colour is stable per user. */
export function Avatar({ user, small = false }: { user: UserRef; small?: boolean }) {
  const initials = user.name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join("");
  return (
    <span
      className={small ? "avatar small" : "avatar"}
      style={{ background: `hsl(${(user.id * 67) % 360} 45% 32%)` }}
      aria-hidden="true"
    >
      {initials}
    </span>
  );
}

export function Person({ user }: { user: UserRef }) {
  return (
    <span className="person">
      <Avatar user={user} small />
      {user.name}
    </span>
  );
}

/**
 * Modal dialog built on the native <dialog> element, which provides the focus
 * trap, Escape handling, and inert background. Mount it only while it should
 * be open; unmounting closes it and discards the form state inside.
 */
export function Modal({
  title,
  onClose,
  children,
  actions,
  wide = false,
  focusFirstField = true,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  /** Extra controls shown beside the close button. */
  actions?: ReactNode;
  wide?: boolean;
  /** Move focus to the first form field on open; otherwise the browser picks the first control. */
  focusFirstField?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
      // showModal focuses the first focusable element (the close button); for forms the
      // first field is the better starting point.
      if (focusFirstField) d.querySelector<HTMLElement>("input, textarea, select")?.focus();
    }
    return () => d?.close();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <dialog
      ref={ref}
      className={wide ? "modal wide" : "modal"}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault(); // Escape
        onClose();
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose(); // backdrop click
      }}
    >
      <div className="modal-body">
        <div className="modal-head">
          <h2 id={titleId}>{title}</h2>
          <div className="modal-actions">
            {actions}
            <button type="button" className="secondary" aria-label="Close" onClick={onClose}>
              ×
            </button>
          </div>
        </div>
        {children}
      </div>
    </dialog>
  );
}

/** Compact age: "<1h", "5h", "3d", "2w". */
export function fmtDuration(sinceIso: string, now: number = Date.now()): string {
  const ms = Math.max(0, now - new Date(sinceIso).getTime());
  const h = Math.floor(ms / 3_600_000);
  if (h < 1) return "<1h";
  if (h < 24) return `${h}h`;
  const d = Math.floor(h / 24);
  return d < 14 ? `${d}d` : `${Math.floor(d / 7)}w`;
}

/** The viewer's local calendar date as YYYY-MM-DD. */
export function todayLocal(now: Date = new Date()): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

/** Past due and not yet resolved. Dates compare as YYYY-MM-DD strings. */
export function isOverdue(t: { due_date: string | null; status: { category: Category } }, today = todayLocal()): boolean {
  return t.due_date !== null && t.due_date < today && t.status.category !== "done";
}

/** Formats a YYYY-MM-DD date without shifting it across time zones. */
export function fmtDate(d: string): string {
  const [y, m, day] = d.split("-").map(Number);
  return new Date(y, m - 1, day).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export function DueBadge({ ticket }: { ticket: { due_date: string | null; status: { category: Category } } }) {
  if (!ticket.due_date) return null;
  const today = todayLocal();
  if (isOverdue(ticket, today)) {
    return (
      <span className="due overdue" title={`Overdue since ${ticket.due_date}`}>
        <span aria-hidden="true">⚠ </span>Overdue {fmtDate(ticket.due_date)}
      </span>
    );
  }
  const label = ticket.due_date === today ? "Due today" : `Due ${fmtDate(ticket.due_date)}`;
  return <span className={ticket.status.category === "done" ? "due done" : "due"}>{label}</span>;
}

/** Flags a ticket that joined its sprint after it started, or was re-estimated during it (FR-64). */
export function ScopeBadge({ scope }: { scope: TicketScope | null }) {
  if (!scope) return null;
  const text = scope.kind === "added" ? "Added mid-sprint" : `Re-estimated${scope.from !== null ? ` from ${scope.from}` : ""}`;
  return (
    <span className="scope-badge" title="This changed after the sprint started">
      <span aria-hidden="true">△ </span>
      {text}
    </span>
  );
}

/**
 * A table that scrolls sideways on a narrow screen. A scrollable area has to be
 * reachable by keyboard, so it becomes a focusable, named region exactly while it
 * overflows, and adds no tab stop when everything fits.
 */
export function ScrollRegion({ label, children }: { label: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [scrolls, setScrolls] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => setScrolls(el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1);
    check();
    const watch = new ResizeObserver(check);
    watch.observe(el);
    if (el.firstElementChild) watch.observe(el.firstElementChild);
    return () => watch.disconnect();
  }, []);
  return (
    <div ref={ref} className="table-wrap" {...(scrolls ? { tabIndex: 0, role: "region", "aria-label": label } : {})}>
      {children}
    </div>
  );
}
