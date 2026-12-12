import { useCallback, useEffect, useState } from "react";
import { ApiError, api, type GroomingDetail } from "./api";
import { useLive } from "./useLive";
import { errorMessage } from "./ui";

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

/** Loads a grooming session and keeps it current (see useLive). */
export function useGrooming(id: number): GroomingLive {
  const [data, setData] = useState<GroomingDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [gone, setGone] = useState(false);

  const load = useCallback(async () => {
    try {
      setData(await api.grooming(id));
      setError(null);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) setGone(true);
      else setError(errorMessage(e));
    }
  }, [id]);
  const { live, refresh } = useLive(`/api/v1/grooming-sessions/${id}/events`, load, !gone);

  useEffect(() => {
    setData(null);
    setGone(false);
    void refresh();
  }, [id, refresh]);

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
