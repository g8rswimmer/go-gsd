import { useEffect, useState, type MouseEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { TicketLink, useOpenTicket } from "../ticketLink";
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
  type KeyboardCoordinateGetter,
} from "@dnd-kit/core";
import { api, canEdit, canMove, type BoardColumnView, type BoardView, type Project, type Status, type Ticket, type Workflow } from "../api";
import { TicketFilters, apiQuery } from "../components/TicketFilters";
import { useProjectCtx } from "../project";
import { Avatar, DueBadge, ErrorNote, Field, PriorityMark, ScopeBadge, errorMessage, fmtDuration, useLoad } from "../ui";
import { SprintHeader } from "../components/SprintHeader";

export function Board() {
  const { project, workflow, users, teams, components, token } = useProjectCtx();
  const [params, setParams] = useSearchParams();
  const boards = useLoad(() => api.boards(project.key), [project.key, token]);
  const board = boards.data?.find((b) => String(b.id) === params.get("board")) ?? boards.data?.[0];

  if (boards.error) return <ErrorNote error={boards.error} />;
  if (!board) return <p className="muted">Loading...</p>;

  return (
    <section>
      <div className="row board-head">
        {boards.data && boards.data.length > 1 ? (
          <Field label="Board">
            <select value={board.id} onChange={(e) => {
              const next = new URLSearchParams(params);
              next.set("board", e.target.value);
              setParams(next, { replace: true });
            }}>
              {boards.data.map((b) => (<option key={b.id} value={b.id}>{b.name}</option>))}
            </select>
          </Field>
        ) : (
          <h2>{board.name}</h2>
        )}
      </div>
      <TicketFilters
        project={project}
        statuses={workflow.statuses}
        users={users}
        teams={teams}
        components={components}
        params={params}
        onChange={(next) => setParams(next, { replace: true })}
        hideStatus
      />
      <Columns boardId={board.id} params={params} workflow={workflow} project={project} token={token} />
    </section>
  );
}

// Left and right arrows carry a picked-up card to the neighbouring column,
// which is what keyboard users want; the default moves it a few pixels.
const columnCoordinates: KeyboardCoordinateGetter = (event, { context: { droppableRects, droppableContainers, collisionRect } }) => {
  const dir = event.code === "ArrowRight" ? 1 : event.code === "ArrowLeft" ? -1 : 0;
  if (!dir || !collisionRect) return undefined;
  event.preventDefault();
  const cols = droppableContainers
    .getEnabled()
    .map((c) => droppableRects.get(c.id))
    .filter((r): r is NonNullable<typeof r> => !!r)
    .sort((a, b) => a.left - b.left);
  if (cols.length === 0) return undefined;
  const cx = collisionRect.left + collisionRect.width / 2;
  let idx = cols.findIndex((r) => cx >= r.left && cx <= r.left + r.width);
  if (idx < 0) idx = dir > 0 ? -1 : cols.length;
  const next = cols[Math.min(cols.length - 1, Math.max(0, idx + dir))];
  return { x: next.left + 12, y: next.top + 56 };
};

type Notice = { kind: "ok" | "error"; text: string };

function Columns({
  boardId,
  params,
  workflow,
  project,
  token,
}: {
  boardId: number;
  params: URLSearchParams;
  workflow: Workflow;
  project: Project;
  token: number;
}) {
  const query = apiQuery(params);
  const [tick, setTick] = useState(0);
  const loaded = useLoad(() => api.boardView(boardId, query), [boardId, query.toString(), token, tick]);
  const [view, setView] = useState<BoardView | null>(null);
  const [dragging, setDragging] = useState<Ticket | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const editable = canEdit(project);

  useEffect(() => {
    if (loaded.data) setView(loaded.data);
  }, [loaded.data]);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: columnCoordinates }),
  );

  const reachable = (col: BoardColumnView, t: Ticket) =>
    !col.status_ids.includes(t.status.id) && col.status_ids.some((id) => canMove(workflow, t.status.id, id));

  function onDragStart(e: DragStartEvent) {
    setNotice(null);
    setDragging((e.active.data.current?.ticket as Ticket | undefined) ?? null);
  }

  async function onDragEnd(e: DragEndEvent) {
    setDragging(null);
    const ticket = e.active.data.current?.ticket as Ticket | undefined;
    const target = e.over?.data.current?.column as BoardColumnView | undefined;
    if (!ticket || !target || target.status_ids.includes(ticket.status.id)) return;

    const to = target.status_ids.find((id) => canMove(workflow, ticket.status.id, id));
    if (to === undefined) {
      setNotice({
        kind: "error",
        text: `${ticket.key} cannot move from ${ticket.status.name} to ${target.name}: the workflow does not allow it.`,
      });
      return;
    }
    const toStatus = workflow.statuses.find((s) => s.id === to) as Status;
    setView((v) => (v ? moveCard(v, ticket, target.id, toStatus) : v));
    try {
      await api.transition(ticket.key, to);
      setNotice({ kind: "ok", text: `${ticket.key} moved to ${toStatus.name}.` });
    } catch (err) {
      setNotice({ kind: "error", text: `${ticket.key} was not moved: ${errorMessage(err)}` });
    }
    setTick((n) => n + 1); // re-read the board so counts and ordering come from the server
  }

  if (loaded.error && !view) return <ErrorNote error={loaded.error} />;
  if (!view) return <p className="muted">Loading...</p>;

  return (
    <>
      {view.board.type === "scrum" && view.sprint && (
        <SprintHeader sprint={view.sprint} project={project} onChanged={() => setTick((n) => n + 1)} />
      )}
      {view.board.type === "scrum" && !view.sprint && (
        <section className="card idle-sprint" aria-label="No active sprint">
          <h2>No active sprint</h2>
          <p className="muted">
            This board shows the work of the running sprint. Plan one from the backlog, then start it.
          </p>
          <Link to={`/p/${project.key}/backlog`} className="button">Plan a sprint</Link>
          <p className="muted small">{view.backlog_count} unfinished tickets in the backlog.</p>
        </section>
      )}
      {(view.board.type !== "scrum" || view.sprint) && (
        <div className="board-meta">
          <Link to={`/p/${project.key}/backlog`}>Backlog ({view.backlog_count})</Link>
          {editable && <span className="muted"> · Drag a card to another column to change its stage.</span>}
        </div>
      )}
      {notice && (
        <p role={notice.kind === "error" ? "alert" : "status"} className={notice.kind === "error" ? "error" : "ok"}>
          {notice.text}
        </p>
      )}
      <ErrorNote error={loaded.error} />
      {(view.board.type !== "scrum" || view.sprint) && (
      <DndContext
        sensors={sensors}
        onDragStart={onDragStart}
        onDragEnd={(e) => void onDragEnd(e)}
        onDragCancel={() => setDragging(null)}
        accessibility={{
          screenReaderInstructions: {
            draggable:
              "To pick up a ticket, press space or enter. Use the left and right arrow keys to move it between columns, then press space or enter to drop it. Press escape to cancel.",
          },
          announcements: {
            onDragStart: ({ active }) => `Picked up ${(active.data.current?.ticket as Ticket | undefined)?.key ?? "a ticket"}.`,
            onDragOver: ({ active, over }) => {
              const t = active.data.current?.ticket as Ticket | undefined;
              const c = over?.data.current?.column as BoardColumnView | undefined;
              return t && c ? `${t.key} is over ${c.name}.` : undefined;
            },
            onDragEnd: ({ active, over }) => {
              const t = active.data.current?.ticket as Ticket | undefined;
              const c = over?.data.current?.column as BoardColumnView | undefined;
              return t && c ? `Dropped ${t.key} on ${c.name}.` : `${t?.key ?? "The ticket"} was not moved.`;
            },
            onDragCancel: ({ active }) => `Cancelled moving ${(active.data.current?.ticket as Ticket | undefined)?.key ?? "the ticket"}.`,
          },
        }}
      >
        <div className="board" aria-label="Kanban board">
          {view.columns.map((col) => (
            <Column
              key={col.id}
              col={col}
              workflow={workflow}
              editable={editable}
              state={!dragging ? "idle" : reachable(col, dragging) ? "reachable" : col.status_ids.includes(dragging.status.id) ? "idle" : "blocked"}
            />
          ))}
        </div>
        <DragOverlay>
          {dragging ? (
            <div className="ticket-card overlay">
              <CardBody ticket={dragging} link={false} />
            </div>
          ) : null}
        </DragOverlay>
      </DndContext>
      )}
    </>
  );
}

/** Moves a card between columns in the local copy so the board responds at once. */
function moveCard(view: BoardView, ticket: Ticket, toColumnId: number, to: Status): BoardView {
  const moved: Ticket = {
    ...ticket,
    status: { id: to.id, name: to.name, category: to.category },
    status_since: new Date().toISOString(),
  };
  return {
    ...view,
    columns: view.columns.map((c) => {
      const had = c.tickets.some((t) => t.id === ticket.id);
      if (!had && c.id !== toColumnId) return c;
      const tickets = c.tickets.filter((t) => t.id !== ticket.id);
      if (c.id === toColumnId) tickets.unshift(moved);
      const wip_count = c.wip_count + (c.id === toColumnId ? 1 : 0) - (had ? 1 : 0);
      return {
        ...c,
        tickets,
        wip_count,
        total: c.total + (c.id === toColumnId ? 1 : 0) - (had ? 1 : 0),
        wip_exceeded: c.wip_limit !== null && wip_count > c.wip_limit,
      };
    }),
  };
}

function Column({
  col,
  workflow,
  editable,
  state,
}: {
  col: BoardColumnView;
  workflow: Workflow;
  editable: boolean;
  state: "idle" | "reachable" | "blocked";
}) {
  const { setNodeRef, isOver } = useDroppable({ id: `col-${col.id}`, data: { column: col }, disabled: !editable });
  const hasDone = col.status_ids.some((id) => workflow.statuses.find((s) => s.id === id)?.category === "done");
  const atLimit = col.wip_limit !== null && col.wip_count === col.wip_limit;
  return (
    <section
      ref={setNodeRef}
      className={`column ${state}${isOver && state === "reachable" ? " over-target" : ""}${col.wip_exceeded ? " wip-over" : ""}`}
      aria-label={`${col.name}, ${col.wip_count} tickets${col.wip_limit !== null ? `, limit ${col.wip_limit}` : ""}${col.wip_exceeded ? ", over the limit" : ""}`}
    >
      <header className="col-head">
        <h3>{col.name}</h3>
        <span className={`wip${col.wip_exceeded ? " over" : atLimit ? " at" : ""}`}>
          {col.wip_count}
          {col.wip_limit !== null && ` / ${col.wip_limit}`}
        </span>
      </header>
      {col.wip_exceeded && col.wip_limit !== null && (
        <p className="wip-warning">
          <span aria-hidden="true">⚠ </span>Over the limit by {col.wip_count - col.wip_limit}
        </p>
      )}
      <ul className="plain cards">
        {col.tickets.map((t) => (
          <li key={t.id}>
            <Card ticket={t} editable={editable} />
          </li>
        ))}
      </ul>
      {col.tickets.length === 0 && <p className="muted small empty">No tickets</p>}
      {col.total > col.tickets.length && <p className="muted small">Showing {col.tickets.length} of {col.total}</p>}
      {hasDone && <p className="muted small">Resolved in the last 14 days</p>}
    </section>
  );
}

function Card({ ticket, editable }: { ticket: Ticket; editable: boolean }) {
  const open = useOpenTicket();
  // A click anywhere on the card opens the ticket; the key is also a real link for keyboard users.
  const onClick = (e: MouseEvent<HTMLElement>) => {
    if (!(e.target as HTMLElement).closest("a")) open(ticket.key);
  };
  const { attributes: dndAttributes, listeners, setNodeRef, setActivatorNodeRef, isDragging } = useDraggable({
    id: `t-${ticket.id}`,
    data: { ticket },
    disabled: !editable,
  });
  // dnd-kit marks the activator a button, but the card holds a link, and a link inside a button is
  // not valid. The card is a focusable group that still lifts with Space or Enter.
  const { role: _role, "aria-pressed": _pressed, ...attributes } = dndAttributes;
  if (!editable) {
    return (
      <div className="ticket-card clickable" onClick={onClick}>
        <CardBody ticket={ticket} link />
      </div>
    );
  }
  return (
    <div
      ref={(el) => {
        setNodeRef(el);
        // Naming the card as the activator means only keys pressed on the card itself start a
        // drag; Enter on the key link inside it follows the link instead.
        setActivatorNodeRef(el);
      }}
      className={`ticket-card draggable clickable${isDragging ? " dragging" : ""}`}
      onClick={onClick}
      {...attributes}
      role="group"
      {...listeners}
      aria-label={`${ticket.key} ${ticket.title}`}
    >
      <CardBody ticket={ticket} link />
    </div>
  );
}

function CardBody({ ticket, link }: { ticket: Ticket; link: boolean }) {
  const done = ticket.checklist.filter((i) => i.done).length;
  return (
    <>
      <div className="tc-top">
        {link ? <TicketLink ticketKey={ticket.key} className="tc-key">{ticket.key}</TicketLink> : <span className="tc-key">{ticket.key}</span>}
        <PriorityMark priority={ticket.priority} />
      </div>
      <div className="tc-title">{ticket.title}</div>
      {(ticket.component || ticket.labels.length > 0) && (
        <div className="tc-chips">
          {ticket.component && <span className="label first">{ticket.component.name}</span>}
          {ticket.labels.slice(0, 2).map((l) => (<span key={l} className="label first">{l}</span>))}
        </div>
      )}
      <div className="tc-meta">
        {ticket.assignee ? <Avatar user={ticket.assignee} small /> : <span className="muted small">Unassigned</span>}
        {ticket.points !== null && <span className="points" title="Story points">{ticket.points}</span>}
        <DueBadge ticket={ticket} />
        <ScopeBadge scope={ticket.scope_change} />
        {ticket.checklist.length > 0 && (
          <span className="muted small" title="Checklist steps done">
            ☑ {done}/{ticket.checklist.length}
          </span>
        )}
        <span className="muted small age" title={`In ${ticket.status.name} since ${new Date(ticket.status_since).toLocaleString()}`}>
          {fmtDuration(ticket.status_since)} in stage
        </span>
      </div>
    </>
  );
}
