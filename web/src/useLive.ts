import { useCallback, useEffect, useRef, useState } from "react";

/** How often to refetch while the live stream is down. */
const FALLBACK_POLL_MS = 3000;
/** The fewest milliseconds between refetches, so a burst of changes costs one or two reads, not one per change. */
const MIN_REFETCH_GAP_MS = 250;

export interface Live {
  /** The live stream is connected; otherwise the page refreshes by polling. */
  live: boolean;
  /** Refetches now, folding changes that arrive during a fetch into one more fetch. */
  refresh: () => Promise<void>;
  /** A refetch asked for by an event or the poll: at once if it has been quiet, otherwise after the gap. */
  requestRefresh: () => void;
}

/**
 * Keeps a page current. The server pushes a "changed" event over Server-Sent
 * Events from `streamPath` whenever the thing changes; the page then runs
 * `fetchNow`, so each person is shown only what they may see. If the stream is
 * down (or the browser cannot hold one) the page polls instead, and refetches
 * once more as soon as the stream returns. `fetchNow` reports its own errors.
 * Set `enabled` to false to stop polling (the thing is gone).
 */
export function useLive(streamPath: string, fetchNow: () => Promise<void>, enabled = true): Live {
  const [live, setLive] = useState(false);
  const fetchRef = useRef(fetchNow);
  fetchRef.current = fetchNow;
  const inFlight = useRef(false);
  const again = useRef(false);
  const lastStart = useRef(0);
  const timer = useRef<number | undefined>(undefined);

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
        await fetchRef.current();
      } while (again.current);
    } finally {
      inFlight.current = false;
    }
  }, []);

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

  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
      timer.current = undefined;
    },
    [streamPath],
  );

  useEffect(() => {
    if (typeof EventSource === "undefined") return;
    const es = new EventSource(streamPath);
    es.onopen = () => setLive(true);
    es.addEventListener("changed", requestRefresh);
    es.onerror = () => setLive(false); // the browser reconnects by itself
    return () => {
      es.close();
      setLive(false);
    };
  }, [streamPath, requestRefresh]);

  useEffect(() => {
    if (live || !enabled) return;
    const t = setInterval(requestRefresh, FALLBACK_POLL_MS);
    return () => clearInterval(t);
  }, [live, enabled, requestRefresh]);

  return { live, refresh, requestRefresh };
}
