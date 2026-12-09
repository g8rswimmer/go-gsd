import { useMemo, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import {
  DECK,
  api,
  canEdit,
  canManageGrooming,
  type GroomingDetail,
  type GroomingRound,
  type GroomingTicket,
  type Project,
  type QueueState,
} from "../api";
import { PokerDeck, VoteResults } from "../components/Poker";
import { useProjectCtx } from "../project";
import { TicketLink } from "../ticketLink";
import { ErrorNote, Field, Modal, StatusBadge, errorMessage } from "../ui";
import { useGrooming } from "../useGrooming";
import { usePagedTickets } from "../usePagedTickets";
import { GroomingStateBadge } from "./GroomingList";

const STATE_LABEL: Record<QueueState, string> = {
  pending: "Queued",
  voting: "Voting",
  revealed: "Revealed",
  accepted: "Estimated",
  skipped: "Skipped",
};
const STATE_CLASS: Record<QueueState, string> = {
  pending: "cat-todo",
  voting: "cat-in_progress",
  revealed: "cat-in_progress",
  accepted: "cat-done",
  skipped: "cat-todo",
};

/** One grooming session: the queue, a preview of the selected ticket, and the vote. */
export function GroomingSessionPage() {
  const { sessionID = "" } = useParams();
  const id = Number(sessionID);
  const { project } = useProjectCtx();
  const g = useGrooming(id);
  const [selected, setSelected] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [renaming, setRenaming] = useState(false);

  const d = g.data;
  const manage = canManageGrooming(project);
  const current = d?.current ?? null;
  const shownKey = selected ?? current?.ticket_key ?? d?.tickets[0]?.key ?? null;
  const shown = d?.tickets.find((t) => t.key === shownKey) ?? null;

  if (g.gone) {
    return (
      <section>
        <p className="crumbs"><Link to={`/p/${project.key}/grooming`}>Grooming</Link></p>
        <p role="status" className="empty-list">This session was deleted or does not exist.</p>
      </section>
    );
  }
  if (!d) return <section>{g.error ? <ErrorNote error={g.error} /> : <p className="muted">Loading...</p>}</section>;

  const open = d.state !== "closed";
  return (
    <section aria-labelledby="session-title">
      <p className="crumbs"><Link to={`/p/${project.key}/grooming`}>Grooming</Link> / {d.name}</p>
      <div className="sprint-section-head">
        <div>
          <h2 id="session-title">{d.name} <GroomingStateBadge state={d.state} /></h2>
          <p className="muted small">
            Facilitator {d.facilitator.name} · {d.ticket_count} {d.ticket_count === 1 ? "ticket" : "tickets"}
            {d.accepted_count > 0 && <> · {d.accepted_count} estimated ({d.accepted_points} points)</>}
            {d.skipped_count > 0 && <> · {d.skipped_count} skipped</>}
          </p>
        </div>
        <div className="sprint-buttons row">
          <span className={`live ${g.live ? "on" : "off"}`} role="status">
            {g.live ? "Live" : "Reconnecting: refreshing every few seconds"}
          </span>
          {manage && open && <button className="secondary" onClick={() => setAdding(true)}>Add tickets</button>}
          {manage && open && <button className="secondary" onClick={() => setRenaming(true)}>Rename</button>}
          {manage && d.state === "planned" && (
            <button disabled={d.ticket_count === 0} onClick={() => void g.act(() => api.startGrooming(id))}>Start session</button>
          )}
          {manage && d.state === "active" && (
            <button onClick={() => void g.act(() => api.closeGrooming(id))}>Close session</button>
          )}
          {manage && d.state !== "active" && <DeleteButton id={id} projectKey={project.key} name={d.name} />}
        </div>
      </div>
      <ErrorNote error={g.actionError ?? g.error} />
      {d.state === "planned" && (
        <p className="notice-box">
          {manage
            ? "Add the tickets to groom, then start the session. Others can open this page now; voting begins once you start."
            : "The facilitator has not started this session yet. This page updates by itself when they do."}
        </p>
      )}
      <Viewers detail={d} />

      <div className="grooming">
        <Queue detail={d} manage={manage} open={open} shownKey={shownKey} onSelect={setSelected} act={g.act} id={id} />
        <div className="grooming-main">
          {shown && <Preview ticket={shown} />}
          {d.state === "active" && (
            <VotePanel
              key={current ? `${current.ticket_key}:${current.round}` : "none"}
              detail={d}
              project={project}
              round={current}
              act={g.act}
              id={id}
            />
          )}
          {d.state === "closed" && (
            <p className="notice-box">
              This session is closed. {d.accepted_count} of {d.ticket_count} tickets were estimated, {d.accepted_points} points in all.
            </p>
          )}
        </div>
      </div>

      {adding && <AddTicketsDialog project={project} detail={d} onClose={() => setAdding(false)} act={g.act} id={id} />}
      {renaming && <RenameDialog name={d.name} onClose={() => setRenaming(false)} act={g.act} id={id} />}
    </section>
  );
}

function Viewers({ detail }: { detail: GroomingDetail }) {
  if (detail.viewers.length === 0) return null;
  return (
    <p className="muted small" aria-label="Watching now">
      Here now: {detail.viewers.map((v) => v.name).join(", ")}
    </p>
  );
}

function DeleteButton({ id, projectKey, name }: { id: number; projectKey: string; name: string }) {
  const navigate = useNavigate();
  const [error, setError] = useState<string | null>(null);
  return (
    <>
      <button
        className="danger"
        onClick={async () => {
          if (!window.confirm(`Delete the session "${name}"? Points already written to tickets stay.`)) return;
          try {
            await api.deleteGrooming(id);
            navigate(`/p/${projectKey}/grooming`);
          } catch (e) {
            setError(errorMessage(e));
          }
        }}
      >
        Delete
      </button>
      <ErrorNote error={error} />
    </>
  );
}

function Queue({
  detail,
  manage,
  open,
  shownKey,
  onSelect,
  act,
  id,
}: {
  detail: GroomingDetail;
  manage: boolean;
  open: boolean;
  shownKey: string | null;
  onSelect: (key: string) => void;
  act: (fn: () => Promise<unknown>) => Promise<void>;
  id: number;
}) {
  const live = detail.state === "active";
  return (
    <nav className="card queue" aria-label="Ticket queue">
      <h3 className="section-title">Queue</h3>
      {detail.tickets.length === 0 && <p className="muted">No tickets yet.</p>}
      <ol className="plain-list">
        {detail.tickets.map((t, i) => (
          <li key={t.key} className={t.key === shownKey ? "queue-row selected" : "queue-row"}>
            <button
              type="button"
              className="queue-pick"
              aria-current={t.key === shownKey ? "true" : undefined}
              onClick={() => onSelect(t.key)}
            >
              <span className="tc-key">{t.key}</span>
              <span className="queue-title">{t.title}</span>
            </button>
            <span className="queue-meta">
              <span className={`badge ${STATE_CLASS[t.state]}`}>{STATE_LABEL[t.state]}</span>
              <Points ticket={t} />
            </span>
            {manage && open && (
              <span className="queue-actions">
                {live && t.state !== "voting" && t.state !== "revealed" && (
                  <button className="secondary" onClick={() => void act(() => api.openGroomingTicket(id, t.key))}>
                    {t.state === "accepted" ? "Re-estimate" : t.state === "skipped" ? "Reopen" : "Vote"}
                  </button>
                )}
                {t.state === "pending" && (
                  <>
                    <button className="secondary" aria-label={`Move ${t.key} up`} disabled={i === 0}
                      onClick={() => void act(() => api.moveGroomingTicket(id, t.key, i))}>↑</button>
                    <button className="secondary" aria-label={`Move ${t.key} down`} disabled={i === detail.tickets.length - 1}
                      onClick={() => void act(() => api.moveGroomingTicket(id, t.key, i + 2))}>↓</button>
                    <button className="secondary" aria-label={`Remove ${t.key} from the queue`}
                      onClick={() => void act(async () => { await api.removeGroomingTicket(id, t.key); })}>×</button>
                  </>
                )}
              </span>
            )}
          </li>
        ))}
      </ol>
    </nav>
  );
}

function Points({ ticket }: { ticket: GroomingTicket }) {
  if (ticket.state === "accepted" && ticket.final_points !== null) {
    return <span className="est" title="Points written to the ticket">{ticket.final_points} pts</span>;
  }
  return ticket.points === null
    ? <span className="muted est">unestimated</span>
    : <span className="est" title="Current estimate">{ticket.points} pts</span>;
}

/** The ticket under discussion: what a participant needs to read before voting. */
function Preview({ ticket }: { ticket: GroomingTicket }) {
  return (
    <article className="card" aria-labelledby="preview-title">
      <div className="row preview-head">
        <h3 id="preview-title" className="section-title">
          <TicketLink ticketKey={ticket.key}>{ticket.key}</TicketLink> {ticket.title}
        </h3>
        <span className="badge cat-todo">{ticket.type}</span>
        <Points ticket={ticket} />
      </div>
      {ticket.description ? <p className="prose">{ticket.description}</p> : <p className="muted">No description.</p>}
      <p className="muted small">
        <TicketLink ticketKey={ticket.key}>Open the full ticket</TicketLink> for comments, checklist, and history.
      </p>
    </article>
  );
}

function VotePanel({
  detail,
  project,
  round,
  act,
  id,
}: {
  detail: GroomingDetail;
  project: Project;
  round: GroomingRound | null;
  act: (fn: () => Promise<unknown>) => Promise<void>;
  id: number;
}) {
  const manage = canManageGrooming(project);
  const next = detail.tickets.find((t) => t.state === "pending");

  if (!round) {
    return (
      <section className="card" aria-labelledby="vote-title">
        <h3 id="vote-title" className="section-title">Voting</h3>
        <p className="muted">No ticket is open for voting.</p>
        {manage && next && (
          <button onClick={() => void act(() => api.openGroomingTicket(id, next.key))}>Open {next.key} for voting</button>
        )}
        {manage && !next && <p className="muted">Every ticket has been estimated or skipped. Close the session when you are done.</p>}
      </section>
    );
  }

  const ticket = detail.tickets.find((t) => t.key === round.ticket_key);
  const revealed = round.state === "revealed";
  const voted = round.votes.length;
  return (
    <section className="card" aria-labelledby="vote-title">
      <h3 id="vote-title" className="section-title">
        Voting on {round.ticket_key} <span className="muted">(round {round.round})</span>
      </h3>
      {canEdit(project) ? (
        <PokerDeck mine={round.my_vote} disabled={revealed} onPick={(c) => void act(() => api.voteGrooming(id, round.ticket_key, c))} />
      ) : (
        <p className="muted">You can watch but not vote in this project.</p>
      )}
      <Participants detail={detail} round={round} />

      {!revealed && manage && (
        <div className="row">
          <button disabled={voted === 0} onClick={() => void act(() => api.revealGrooming(id, round.ticket_key))}>
            Reveal votes ({voted} voted)
          </button>
          <button className="secondary" onClick={() => void act(() => api.skipGrooming(id, round.ticket_key))}>Skip ticket</button>
        </div>
      )}
      {!revealed && !manage && <p className="muted" role="status">{voted === 0 ? "Waiting for votes." : `${voted} voted. The facilitator will reveal the cards.`}</p>}

      {revealed && round.stats && (
        <>
          <p className="sr-only" role="status">Votes revealed.</p>
          <VoteResults stats={round.stats} />
          {manage && ticket ? (
            <AcceptForm ticket={ticket} round={round} act={act} id={id} />
          ) : (
            <p className="muted">The facilitator will settle on the points.</p>
          )}
        </>
      )}
    </section>
  );
}

/** Everyone in the room or in the vote: who has voted and, after the reveal, their cards. */
function Participants({ detail, round }: { detail: GroomingDetail; round: GroomingRound }) {
  const rows = useMemo(() => {
    const byId = new Map<number, { name: string; here: boolean; vote?: GroomingRound["votes"][number] }>();
    for (const v of detail.viewers) byId.set(v.id, { name: v.name, here: true });
    for (const v of round.votes) byId.set(v.user.id, { name: v.user.name, here: byId.get(v.user.id)?.here ?? false, vote: v });
    return [...byId.values()].sort((a, b) => a.name.localeCompare(b.name));
  }, [detail.viewers, round.votes]);
  const revealed = round.state === "revealed";
  return (
    <ul className="voters" aria-label="Participants">
      {rows.map((r) => (
        <li key={r.name} className={r.here ? "" : "away"}>
          <span>{r.name}{!r.here && <span className="muted small"> (away)</span>}</span>
          <span className="voter-card">
            {r.vote ? (
              revealed ? (r.vote.unsure ? "?" : r.vote.value) : <span className="ok">Voted</span>
            ) : (
              <span className="muted">Not voted</span>
            )}
          </span>
        </li>
      ))}
    </ul>
  );
}

function AcceptForm({
  ticket,
  round,
  act,
  id,
}: {
  ticket: GroomingTicket;
  round: GroomingRound;
  act: (fn: () => Promise<unknown>) => Promise<void>;
  id: number;
}) {
  const suggested = round.stats?.suggested ?? null;
  const [points, setPoints] = useState<number>(suggested ?? ticket.points ?? DECK[0]);
  return (
    <div className="accept">
      <p className="muted small">
        {suggested !== null
          ? round.stats?.consensus
            ? `Suggested ${suggested}: everyone agreed.`
            : `Suggested ${suggested}: the average, rounded to the nearest card.`
          : "Every vote was a ?: pick a card, or vote again."}
        {ticket.points !== null && <> The ticket is currently {ticket.points} points.</>}
      </p>
      <div className="row">
        <Field label="Points to accept">
          <select value={points} onChange={(e) => setPoints(Number(e.target.value))}>
            {DECK.map((c) => <option key={c} value={c}>{c}</option>)}
          </select>
        </Field>
        <button onClick={() => void act(() => api.acceptGrooming(id, round.ticket_key, points))}>
          Accept {points} {points === 1 ? "point" : "points"}
        </button>
        <button className="secondary" onClick={() => void act(() => api.revoteGrooming(id, round.ticket_key))}>Vote again</button>
        <button className="secondary" onClick={() => void act(() => api.skipGrooming(id, round.ticket_key))}>Skip</button>
      </div>
    </div>
  );
}

function RenameDialog({ name, onClose, act, id }: { name: string; onClose: () => void; act: (fn: () => Promise<unknown>) => Promise<void>; id: number }) {
  const [value, setValue] = useState(name);
  async function submit(e: FormEvent) {
    e.preventDefault();
    await act(() => api.renameGrooming(id, value));
    onClose();
  }
  return (
    <Modal title="Rename session" onClose={onClose}>
      <form onSubmit={submit} className="stack">
        <Field label="Name"><input required maxLength={100} value={value} onChange={(e) => setValue(e.target.value)} /></Field>
        <div className="row">
          <button type="submit">Save</button>
          <button type="button" className="secondary" onClick={onClose}>Cancel</button>
        </div>
      </form>
    </Modal>
  );
}

/** Pick tickets of the project to add to the queue. */
function AddTicketsDialog({
  project,
  detail,
  onClose,
  act,
  id,
}: {
  project: Project;
  detail: GroomingDetail;
  onClose: () => void;
  act: (fn: () => Promise<unknown>) => Promise<void>;
  id: number;
}) {
  const [search, setSearch] = useState("");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const queued = new Set(detail.tickets.map((t) => t.key));
  const query = useMemo(() => {
    const q = new URLSearchParams();
    if (search.trim()) q.set("q", search.trim());
    return q;
  }, [search]);
  const list = usePagedTickets((q) => api.tickets(project.key, q), query, [project.key]);

  function toggle(key: string) {
    setPicked((p) => {
      const n = new Set(p);
      if (n.has(key)) n.delete(key);
      else n.add(key);
      return n;
    });
  }

  return (
    <Modal title="Add tickets to the queue" onClose={onClose} wide>
      <div className="stack">
        <Field label="Search tickets">
          <input type="search" value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Title or description" />
        </Field>
        <ErrorNote error={list.error} />
        {list.loaded && list.tickets.length === 0 && <p className="muted">No tickets match.</p>}
        <ul className="plain-list picker" aria-label="Tickets">
          {list.tickets.map((t) => (
            <li key={t.key}>
              <label className="check">
                <input
                  type="checkbox"
                  checked={queued.has(t.key) || picked.has(t.key)}
                  disabled={queued.has(t.key)}
                  onChange={() => toggle(t.key)}
                />
                <span className="tc-key">{t.key}</span>
                <span className="queue-title">{t.title}</span>
                <StatusBadge status={t.status} />
                <span className="muted est">{t.points === null ? "unestimated" : `${t.points} pts`}</span>
                {queued.has(t.key) && <span className="muted small">in the queue</span>}
              </label>
            </li>
          ))}
        </ul>
        {list.next != null && <button className="secondary" onClick={() => void list.loadMore()}>Load more</button>}
        <div className="row">
          <button
            disabled={picked.size === 0}
            onClick={async () => {
              await act(() => api.addGroomingTickets(id, [...picked]));
              onClose();
            }}
          >
            Add {picked.size} {picked.size === 1 ? "ticket" : "tickets"}
          </button>
          <button className="secondary" onClick={onClose}>Cancel</button>
        </div>
      </div>
    </Modal>
  );
}
