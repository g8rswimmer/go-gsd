import { useCallback, useEffect, useState, type ReactNode } from "react";
import type { Category, Priority, StatusRef } from "./api";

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
