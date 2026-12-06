import { useCallback, useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import type { Category, Priority, StatusRef, UserRef } from "./api";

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
export function Tabs({ label, tabs }: { label: string; tabs: TabSpec[] }) {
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

  return (
    <div className="tabs">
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
      style={{ background: `hsl(${(user.id * 67) % 360} 45% 36%)` }}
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
export function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) {
      d.showModal();
      // showModal focuses the first focusable element (the close button); the
      // first form field is the better starting point.
      d.querySelector<HTMLElement>("input, textarea, select")?.focus();
    }
    return () => d?.close();
  }, []);

  return (
    <dialog
      ref={ref}
      className="modal"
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
          <button type="button" className="secondary" aria-label="Close" onClick={onClose}>
            ×
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
