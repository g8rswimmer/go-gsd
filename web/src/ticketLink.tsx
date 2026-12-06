import type { ReactNode } from "react";
import { Link, useLocation, useNavigate, type To } from "react-router-dom";

/** The query parameter that holds the ticket open in the modal. */
export const TICKET_PARAM = "ticket";

const withTicket = (search: string, key: string) => {
  const p = new URLSearchParams(search);
  p.set(TICKET_PARAM, key);
  return "?" + p.toString();
};

/**
 * Opens a ticket in a modal over the current page by adding ?ticket=KEY to the
 * URL, so the modal can be linked to and the Back button closes it. Opening a
 * ticket from inside the modal replaces the current one instead of stacking.
 */
export function useTicketTo() {
  const loc = useLocation();
  return (key: string): To => ({ pathname: loc.pathname, search: withTicket(loc.search, key) });
}

export function TicketLink({ ticketKey, className, children }: { ticketKey: string; className?: string; children: ReactNode }) {
  const loc = useLocation();
  const to = useTicketTo()(ticketKey);
  const inModal = new URLSearchParams(loc.search).has(TICKET_PARAM);
  return (
    <Link to={to} state={{ modal: true }} replace={inModal} className={className}>
      {children}
    </Link>
  );
}

export function useOpenTicket() {
  const navigate = useNavigate();
  const to = useTicketTo();
  return (key: string) => navigate(to(key), { state: { modal: true } });
}

/** Closes the ticket modal: back, if we opened it from this page, otherwise drop the parameter. */
export function useCloseTicket() {
  const loc = useLocation();
  const navigate = useNavigate();
  return () => {
    if ((loc.state as { modal?: boolean } | null)?.modal) {
      navigate(-1);
      return;
    }
    const p = new URLSearchParams(loc.search);
    p.delete(TICKET_PARAM);
    navigate({ pathname: loc.pathname, search: p.toString() ? "?" + p.toString() : "" }, { replace: true });
  };
}
