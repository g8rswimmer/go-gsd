import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, api, type GroomingDetail } from "./api";
import { errorMessage } from "./ui";

/** How often to refetch while the live stream is down. */
const FALLBACK_POLL_MS = 3000;
/** The fewest milliseconds between refetches, so a burst of changes costs one or two reads, not one per change. */
const MIN_REFETCH_GAP_MS = 250;

export interface GroomingLive {
  data: GroomingDetail | null;
  error: string | null;
  /** The session was deleted (or never existed). */
  gone: boolean;
  /** The live stream is connected; otherwise the page refreshes by polling. */
  live: boolean;
  /** Runs a change, shows its answer at once, and reports an error without losing the page. */
  act: (fn: () => Promise<GroomingDetail | unknown>) => Promise<void>;
  /** The last action's error, cleared by the next action. */
  actionError: string | null;
}

/**
 * Loads a grooming session and keeps it current. The server pushes a "changed"
 * event over Server-Sent Events whenever the session changes; the page then
 * refetches it, so each person is shown only what they may see. If the stream is
 * down (or the browser cannot hold one) the page polls instead, and refetches
 * once more as soon as the stream returns.
 */
export function useGrooming(id: number): GroomingLive {
  const [data, setData] = useState<GroomingDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [gone, setGone] = useState(false);
  const [live, setLive] = useState(false);
  const inFlight = useRef(false);
  const again = useRef(false);
  const lastStart = useRef(0);
  const timer = useRef<number | undefined>(undefined);

  // Refetches, folding changes that arrive during a fetch into one more fetch.
  const refresh = useCallback(async () => {
    if (inFlight.current) {
      again.current = true;
      return;
    }
    inFlight.current = true;
    try {
      do {
        again.current = false;
        lastStart.current = Date.now();
        try {
          setData(await api.grooming(id));
          setError(null);
        } catch (e) {
          if (e instanceof ApiError && e.status === 404) setGone(true);
          else setError(errorMessage(e));
        }
      } while (again.current);
    } finally {
      inFlight.current = false;
    }
  }, [id]);

  // A refetch asked for by an event or the poll: at once if it has been quiet, otherwise after the gap.
  const requestRefresh = useCallback(() => {
    const wait = lastStart.current + MIN_REFETCH_GAP_MS - Date.now();
    if (wait <= 0) void refresh();
    else if (timer.current === undefined) {
      timer.current = window.setTimeout(() => {
        timer.current = undefined;
        void refresh();
      }, wait);
    }
  }, [refresh]);

  useEffect(() => {
    setData(null);
    setGone(false);
    void refresh();
    return () => {
      window.clearTimeout(timer.current);
      timer.current = undefined;
    };
  }, [refresh]);

  useEffect(() => {
    if (typeof EventSource === "undefined") return;
    const es = new EventSource(`/api/v1/grooming-sessions/${id}/events`);
    es.onopen = () => setLive(true);
    es.addEventListener("changed", requestRefresh);
    es.onerror = () => setLive(false); // the browser reconnects by itself
    return () => {
      es.close();
      setLive(false);
    };
  }, [id, requestRefresh]);

  useEffect(() => {
    if (live || gone) return;
    const t = setInterval(requestRefresh, FALLBACK_POLL_MS);
    return () => clearInterval(t);
  }, [live, gone, requestRefresh]);

  const act = useCallback(
    async (fn: () => Promise<GroomingDetail | unknown>) => {
      setActionError(null);
      try {
        const out = await fn();
        if (out && typeof out === "object" && "tickets" in out) setData(out as GroomingDetail);
        else await refresh();
      } catch (e) {
        setActionError(errorMessage(e));
        void refresh(); // someone else may have changed things; show how they are now
      }
    },
    [refresh],
  );

  return { data, error, gone, live, act, actionError };
}
