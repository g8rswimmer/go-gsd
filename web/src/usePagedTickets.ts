import { useEffect, useState } from "react";
import type { Ticket, TicketList } from "./api";
import { errorMessage, useLoad } from "./ui";

/**
 * Loads the first page of a cursor-paginated ticket list and appends further
 * pages on demand. The list restarts whenever deps or the query change.
 */
export function usePagedTickets(
  fetchPage: (query: URLSearchParams) => Promise<TicketList>,
  query: URLSearchParams,
  deps: unknown[],
) {
  const key = query.toString();
  const first = useLoad(() => fetchPage(query), [...deps, key]);
  const [more, setMore] = useState<Ticket[]>([]);
  const [cursor, setCursor] = useState<number | null | undefined>(undefined);
  const [moreError, setMoreError] = useState<string | null>(null);

  useEffect(() => {
    setMore([]);
    setCursor(undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, key]);

  const tickets = first.data ? [...first.data.items, ...more] : [];
  const next = cursor === undefined ? (first.data?.next_cursor ?? null) : cursor;

  async function loadMore() {
    if (next == null) return;
    setMoreError(null);
    try {
      const q = new URLSearchParams(query);
      q.set("after", String(next));
      const page = await fetchPage(q);
      setMore((m) => [...m, ...page.items]);
      setCursor(page.next_cursor);
    } catch (err) {
      setMoreError(errorMessage(err));
    }
  }

  return { tickets, loaded: first.data !== null, loading: first.loading, error: first.error ?? moreError, next, loadMore };
}
