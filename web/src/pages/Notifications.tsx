import { useEffect, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { api, type DueItem, type Notification, type ReminderResult } from "../api";
import { NOTIFICATIONS_CHANGED } from "../components/NotificationBell";
import { useAuth } from "../auth";
import { ErrorNote, errorMessage, fmtTime, Pin } from "../ui";

const PAGE = 30;

function changed() {
  window.dispatchEvent(new Event(NOTIFICATIONS_CHANGED));
}

function TicketLine({ t }: { t: { key: string; title: string } }) {
  return (
    <>
      <Link to={`/t/${t.key}`}>{t.key}</Link> {t.title}
    </>
  );
}

function DueList({ items, kind }: { items: DueItem[]; kind: "due" | "overdue" | "escalated" }) {
  return (
    <ul className="due-list">
      {items.map((i) => (
        <li key={i.key}>
          <Link to={`/t/${i.key}`}>{i.key}</Link> {i.title}{" "}
          <span className={`label ${kind === "due" ? "" : "warn"}`}>
            {kind === "due" ? `due ${i.due_date}` : `${i.days_overdue ?? 0} day${i.days_overdue === 1 ? "" : "s"} overdue`}
          </span>
          {kind === "escalated" && <span className="muted small"> · {i.assignee ? `assigned to ${i.assignee}` : "unassigned"}</span>}
        </li>
      ))}
    </ul>
  );
}

function Body({ n }: { n: Notification }): ReactNode {
  const who = n.actor?.name ?? "Someone";
  const excerpt = n.data.excerpt ? <blockquote>{n.data.excerpt}</blockquote> : null;
  switch (n.type) {
    case "assigned":
      return <p>{who} assigned you {n.ticket && <TicketLine t={n.ticket} />}</p>;
    case "mentioned":
      return <><p>{who} mentioned you on {n.ticket && <TicketLine t={n.ticket} />}</p>{excerpt}</>;
    case "commented":
      return <><p>{who} commented on {n.ticket && <TicketLine t={n.ticket} />}</p>{excerpt}</>;
    case "reminder": {
      const due = n.data.due ?? [];
      const overdue = n.data.overdue ?? [];
      return (
        <>
          <p><strong>Reminder:</strong> {overdue.length > 0 && `${overdue.length} of your tickets ${overdue.length === 1 ? "is" : "are"} overdue`}
            {overdue.length > 0 && due.length > 0 && " and "}
            {due.length > 0 && `${due.length} ${due.length === 1 ? "is" : "are"} due today or tomorrow`}</p>
          {overdue.length > 0 && <DueList items={overdue} kind="overdue" />}
          {due.length > 0 && <DueList items={due} kind="due" />}
        </>
      );
    }
    case "escalation": {
      const tickets = n.data.tickets ?? [];
      return (
        <>
          <p><strong>Escalation:</strong> {tickets.length} ticket{tickets.length === 1 ? " has" : "s have"} stayed overdue</p>
          <DueList items={tickets} kind="escalated" />
        </>
      );
    }
  }
}

/** Everything that happened that concerns you: assignments, mentions, comments, and reminders. */
export function Notifications() {
  const { user } = useAuth();
  const [items, setItems] = useState<Notification[] | null>(null);
  const [next, setNext] = useState<number | undefined>();
  const [unread, setUnread] = useState(0);
  const [onlyUnread, setOnlyUnread] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [reminded, setReminded] = useState<ReminderResult | null>(null);

  const query = (before?: number) =>
    `?limit=${PAGE}${onlyUnread ? "&unread=true" : ""}${before ? `&before=${before}` : ""}`;

  async function load(more = false) {
    setError(null);
    try {
      const page = await api.notifications(query(more ? next : undefined));
      setItems((cur) => (more && cur ? [...cur, ...page.items] : page.items));
      setNext(page.next_cursor);
      setUnread(page.unread);
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [onlyUnread]);

  async function read(n: Notification) {
    if (n.read_at) return;
    try {
      await api.markNotificationRead(n.id);
      setItems((cur) => cur?.map((x) => (x.id === n.id ? { ...x, read_at: new Date().toISOString() } : x)) ?? null);
      setUnread((u) => Math.max(0, u - 1));
      changed();
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  async function readAll() {
    try {
      await api.markAllNotificationsRead();
      await load();
      changed();
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  async function remind() {
    setError(null);
    try {
      setReminded(await api.runReminders());
      await load();
      changed();
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  return (
    <main>
      <Pin level="head">
      <p className="crumbs"><Link to="/">Projects</Link> / Notifications</p>
      <div className="page-head">
        <h1>Notifications {unread > 0 && <span className="muted">({unread} unread)</span>}</h1>
        <div className="actions">
          <label className="inline-check">
            <input type="checkbox" checked={onlyUnread} onChange={(e) => setOnlyUnread(e.target.checked)} /> Unread only
          </label>
          <button className="secondary" disabled={unread === 0} onClick={() => void readAll()}>Mark all read</button>
        </div>
      </div>
      </Pin>
      <ErrorNote error={error} />
      {user?.role === "admin" && (
        <div className="card reminders-admin">
          <button className="secondary" onClick={() => void remind()}>Send reminders now</button>
          <span className="muted small">
            The server does this on a schedule. Each person gets at most one reminder digest and one escalation digest a day.
          </span>
          {reminded && (
            <p role="status" className="ok">
              {reminded.reminders + reminded.escalations === 0
                ? "Nothing to send: everyone due a reminder has had today's."
                : `Sent ${reminded.reminders} reminder digest${reminded.reminders === 1 ? "" : "s"} (${reminded.tickets} ticket${reminded.tickets === 1 ? "" : "s"}) and ${reminded.escalations} escalation${reminded.escalations === 1 ? "" : "s"} (${reminded.escalated} ticket${reminded.escalated === 1 ? "" : "s"}).`}
            </p>
          )}
        </div>
      )}
      {!items ? (
        <p className="muted">Loading...</p>
      ) : items.length === 0 ? (
        <p className="empty-report">{onlyUnread ? "Nothing unread." : "Nothing yet. You will be told when you are assigned a ticket, mentioned in a comment, or a ticket of yours is due."}</p>
      ) : (
        <ul className="notifications">
          {items.map((n) => (
            <li key={n.id} className={n.read_at ? "read" : "unread"} data-type={n.type}>
              <div className="n-body" onClick={() => void read(n)}>
                <Body n={n} />
                <span className="muted small">{fmtTime(n.created_at)}</span>
              </div>
              {!n.read_at && (
                <button className="secondary" onClick={() => void read(n)}>Mark read</button>
              )}
            </li>
          ))}
        </ul>
      )}
      {next && <button className="secondary" onClick={() => void load(true)}>Load more</button>}
    </main>
  );
}
