import { useEffect, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router-dom";
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  closestCorners,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from "@dnd-kit/core";
import { SortableContext, arrayMove, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { api, canEdit, canManageSprints, type EpicProgress, type PlanningView, type Project, type Sprint, type Ticket } from "../api";
import { CompleteSprintDialog } from "../components/CompleteSprintDialog";
import { ScopeSummary, sprintDates } from "../components/SprintHeader";
import { SprintFormDialog, StartSprintDialog } from "../components/SprintDialogs";
import { TicketFilters, apiQuery } from "../components/TicketFilters";
import { useProjectCtx } from "../project";
import { TicketLink } from "../ticketLink";
import { Avatar, ErrorNote, ScopeBadge, StatusBadge, errorMessage, useLoad } from "../ui";

/** One list the planning view can hold: a sprint, or the backlog. */
interface PlanList {
  id: string; // "backlog" or "sprint-<id>"
  sprint: Sprint | null;
  tickets: Ticket[];
}

const toLists = (plan: PlanningView): PlanList[] => [
  ...plan.sprints.map((sp) => ({ id: `sprint-${sp.sprint.id}`, sprint: sp.sprint, tickets: sp.tickets })),
  { id: "backlog", sprint: null, tickets: plan.backlog.tickets },
];

type Notice = { kind: "ok" | "error"; text: string };

/**
 * The scrum backlog: active and planned sprints above the ranked backlog.
 * Drag tickets (or use the keyboard, or the "Move to" menu) to rank them and to
 * move them between the backlog and sprints.
 */
export function Planning({ boardId, heading }: { boardId: number; heading?: ReactNode }) {
  const { project, workflow, users, teams, components, token } = useProjectCtx();
  const [params, setParams] = useSearchParams();
  const query = apiQuery(params);
  const [tick, setTick] = useState(0);
  const loaded = useLoad(() => api.planning(boardId, query), [boardId, query.toString(), token, tick]);
  const epics = useLoad(() => api.epics(project.key), [project.key, token, tick]);
  const [plan, setPlan] = useState<PlanningView | null>(null);
  const [dragging, setDragging] = useState<Ticket | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [dialog, setDialog] = useState<null | { kind: "new" } | { kind: "edit" | "start" | "complete"; sprint: Sprint }>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const editable = canEdit(project);
  const manage = canManageSprints(project);
  const reload = () => setTick((n) => n + 1);

  useEffect(() => {
    if (loaded.data) setPlan(loaded.data);
  }, [loaded.data]);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  if (loaded.error && !plan) return <ErrorNote error={loaded.error} />;
  if (!plan) return <p className="muted">Loading...</p>;
  const lists = toLists(plan);
  const sprintOptions = plan.sprints.map((s) => s.sprint);

  const find = (listId: string) => lists.find((l) => l.id === listId);
  const sprintIdOf = (listId: string): number | null => (listId === "backlog" ? null : Number(listId.replace("sprint-", "")));
  const listName = (l: PlanList) => (l.sprint ? l.sprint.name : "the backlog");

  async function move(ticket: Ticket, body: { sprint_id?: number | null; before?: string; after?: string }, message: string, optimistic?: PlanningView) {
    if (optimistic) setPlan(optimistic);
    try {
      await api.rankTicket(ticket.key, body);
      setNotice({ kind: "ok", text: message });
    } catch (err) {
      setNotice({ kind: "error", text: `${ticket.key} was not moved: ${errorMessage(err)}` });
    }
    reload();
  }

  function onDragEnd(e: DragEndEvent) {
    setDragging(null);
    const ticket = e.active.data.current?.ticket as Ticket | undefined;
    const from = e.active.data.current?.list as string | undefined;
    if (!ticket || !from || !e.over) return;
    const overId = String(e.over.id);
    const to = overId.startsWith("t-") ? (e.over.data.current?.list as string) : overId;
    const target = find(to);
    const source = find(from);
    if (!target || !source) return;

    const items = target.tickets;
    let order: Ticket[];
    if (from === to) {
      const oldIndex = items.findIndex((t) => t.id === ticket.id);
      const overIndex = overId.startsWith("t-") ? items.findIndex((t) => `t-${t.id}` === overId) : items.length - 1;
      if (oldIndex === overIndex) return;
      order = arrayMove(items, oldIndex, overIndex);
    } else {
      let index = items.length;
      if (overId.startsWith("t-")) {
        const overIndex = items.findIndex((t) => `t-${t.id}` === overId);
        const translated = e.active.rect.current.translated;
        const below = translated && e.over.rect && translated.top > e.over.rect.top + e.over.rect.height / 2;
        index = overIndex + (below ? 1 : 0);
      }
      order = [...items.slice(0, index), ticket, ...items.slice(index)];
    }
    const at = order.findIndex((t) => t.id === ticket.id);
    const prev = order[at - 1];
    const next = order[at + 1];
    const body: { sprint_id?: number | null; before?: string; after?: string } = {};
    if (from !== to) body.sprint_id = sprintIdOf(to);
    if (prev) body.after = prev.key;
    else if (next) body.before = next.key;

    const optimistic: PlanningView = {
      ...plan!,
      sprints: plan!.sprints.map((sp) => {
        const id = `sprint-${sp.sprint.id}`;
        if (id === to) return { ...sp, tickets: order };
        if (id === from) return { ...sp, tickets: sp.tickets.filter((t) => t.id !== ticket.id) };
        return sp;
      }),
      backlog: { ...plan!.backlog, tickets: to === "backlog" ? order : from === "backlog" ? plan!.backlog.tickets.filter((t) => t.id !== ticket.id) : plan!.backlog.tickets },
    };
    let message = from === to ? `${ticket.key} reranked in ${listName(target)}.` : `${ticket.key} moved to ${listName(target)}.`;
    const running = (l: PlanList) => l.sprint?.state === "active";
    if (from !== to && (running(target) || running(source))) {
      message += running(target)
        ? " That sprint has started, so this is flagged as a scope change."
        : ` ${source.sprint?.name} has started, so this is flagged as a scope change.`;
    }
    void move(ticket, body, message, optimistic);
  }

  async function loadMoreBacklog() {
    if (plan!.backlog.next_cursor == null) return;
    setLoadingMore(true);
    try {
      const q = new URLSearchParams(query);
      q.set("after_rank", String(plan!.backlog.next_cursor));
      const more = await api.planning(boardId, q);
      setPlan((p) => (p ? { ...p, backlog: { ...more.backlog, tickets: [...p.backlog.tickets, ...more.backlog.tickets] } } : p));
    } catch (err) {
      setNotice({ kind: "error", text: errorMessage(err) });
    } finally {
      setLoadingMore(false);
    }
  }

  const selectedEpic = params.get("epic");
  const setEpic = (key: string | null) => {
    const next = new URLSearchParams(params);
    if (key && key !== selectedEpic) next.set("epic", key);
    else next.delete("epic");
    setParams(next, { replace: true });
  };

  return (
    <>
      <TicketFilters
        heading={heading}
        project={project}
        statuses={workflow.statuses}
        users={users}
        teams={teams}
        components={components}
        params={params}
        onChange={(next) => setParams(next, { replace: true })}
      />
    <div className="planning">
      <EpicPanel epics={epics.data ?? []} selected={selectedEpic} onSelect={setEpic} error={epics.error} />
      <div className="planning-main">
        <div className="row planning-actions">
          <p className="muted">
            Drag tickets by their handle to rank them or to move them between the backlog and sprints.
          </p>
          {manage && <button className="secondary" onClick={() => setDialog({ kind: "new" })}>Create sprint</button>}
        </div>
        {notice && (
          <p role={notice.kind === "error" ? "alert" : "status"} className={notice.kind === "error" ? "error" : "ok"}>
            {notice.text}
          </p>
        )}
        <ErrorNote error={loaded.error} />

        <DndContext
          sensors={sensors}
          collisionDetection={closestCorners}
          onDragStart={(e: DragStartEvent) => {
            setNotice(null);
            setDragging((e.active.data.current?.ticket as Ticket | undefined) ?? null);
          }}
          onDragEnd={onDragEnd}
          onDragCancel={() => setDragging(null)}
          accessibility={{
            screenReaderInstructions: {
              draggable:
                "To pick up a ticket, press space or enter on its handle. Use the arrow keys to move it within or between lists, then press space or enter to drop it. Press escape to cancel.",
            },
          }}
        >
          {plan.sprints.map((sp) => (
            <SprintSection
              key={sp.sprint.id}
              list={{ id: `sprint-${sp.sprint.id}`, sprint: sp.sprint, tickets: sp.tickets }}
              project={project}
              editable={editable}
              manage={manage}
              sprints={sprintOptions}
              onMove={(t, sprintId) => move(t, { sprint_id: sprintId }, `${t.key} moved to ${sprintId === null ? "the backlog" : (sprintOptions.find((s) => s.id === sprintId)?.name ?? "the sprint")}.`)}
              onChanged={reload}
              onError={(text) => setNotice({ kind: "error", text })}
              onDialog={setDialog}
              onDeleted={() => {
                setNotice({ kind: "ok", text: `${sp.sprint.name} was deleted; its tickets are back in the backlog.` });
                reload();
              }}
            />
          ))}
          <SprintSection
            list={{ id: "backlog", sprint: null, tickets: plan.backlog.tickets }}
            backlog={plan.backlog}
            project={project}
            editable={editable}
            manage={manage}
            sprints={sprintOptions}
            onMove={(t, sprintId) => move(t, { sprint_id: sprintId }, `${t.key} moved to ${sprintOptions.find((s) => s.id === sprintId)?.name ?? "the sprint"}.`)}
            onChanged={reload}
            onError={(text) => setNotice({ kind: "error", text })}
            onDialog={setDialog}
            onDeleted={reload}
            onLoadMore={() => void loadMoreBacklog()}
            loadingMore={loadingMore}
          />
          <DragOverlay>
            {dragging ? (
              <div className="plan-row overlay">
                <span className="tc-key">{dragging.key}</span>
                <span className="plan-title">{dragging.title}</span>
              </div>
            ) : null}
          </DragOverlay>
        </DndContext>
      </div>

      {dialog?.kind === "new" && (
        <SprintFormDialog project={project} onClose={() => setDialog(null)} onSaved={() => { setDialog(null); reload(); }} />
      )}
      {dialog?.kind === "edit" && (
        <SprintFormDialog project={project} sprint={dialog.sprint} onClose={() => setDialog(null)} onSaved={() => { setDialog(null); reload(); }} />
      )}
      {dialog?.kind === "start" && (
        <StartSprintDialog
          sprint={dialog.sprint}
          onClose={() => setDialog(null)}
          onStarted={() => {
            setDialog(null);
            setNotice({ kind: "ok", text: `${dialog.sprint.name} started.` });
            reload();
          }}
        />
      )}
      {dialog?.kind === "complete" && (
        <CompleteSprintDialog
          sprint={dialog.sprint}
          project={project}
          onClose={() => setDialog(null)}
          onCompleted={() => {
            setDialog(null);
            setNotice({ kind: "ok", text: `${dialog.sprint.name} completed.` });
            reload();
          }}
        />
      )}
    </div>
    </>
  );
}

type DialogState = null | { kind: "new" } | { kind: "edit" | "start" | "complete"; sprint: Sprint };

function SprintSection({
  list,
  backlog,
  project,
  editable,
  manage,
  sprints,
  onMove,
  onChanged,
  onError,
  onDialog,
  onDeleted,
  onLoadMore,
  loadingMore,
}: {
  list: PlanList;
  backlog?: PlanningView["backlog"];
  project: Project;
  editable: boolean;
  manage: boolean;
  sprints: Sprint[];
  onMove: (t: Ticket, sprintId: number | null) => void;
  onChanged: () => void;
  onError: (text: string) => void;
  onDialog: (d: DialogState) => void;
  onDeleted: () => void;
  onLoadMore?: () => void;
  loadingMore?: boolean;
}) {
  const { setNodeRef } = useDroppable({ id: list.id, data: { list: list.id } });
  const sp = list.sprint;
  const points = list.tickets.reduce((n, t) => n + (t.points ?? 0), 0);
  const heading = sp ? sp.name : "Backlog";
  const shownPoints = backlog ? backlog.points : sp ? sp.points : points;
  const count = backlog ? backlog.total : sp ? sp.ticket_count : list.tickets.length;

  async function remove() {
    if (!sp || !window.confirm(`Delete ${sp.name}? Its tickets go back to the backlog.`)) return;
    try {
      await api.deleteSprint(sp.id);
      onDeleted();
    } catch (err) {
      onError(errorMessage(err));
    }
  }

  return (
    <section className={`sprint-section card${sp?.state === "active" ? " running" : ""}`} aria-label={heading}>
      <header className="sprint-section-head">
        <div>
          <h2>{heading}</h2>
          {sp && (
            <p className="muted small">
              <span className={`badge ${sp.state === "active" ? "cat-in_progress" : "cat-todo"}`}>{sp.state === "active" ? "Active" : "Planned"}</span>{" "}
              {sprintDates(sp)}
            </p>
          )}
          {sp?.goal && <p className="prose small">{sp.goal}</p>}
        </div>
        <div className="sprint-totals">
          <span title="Tickets">{count} {count === 1 ? "ticket" : "tickets"}</span>
          <span className="points" title="Story points">{shownPoints} pts</span>
        </div>
        {sp && manage && (
          <div className="row sprint-buttons">
            {sp.state === "planned" && <button onClick={() => onDialog({ kind: "start", sprint: sp })}>Start sprint</button>}
            {sp.state === "active" && <button onClick={() => onDialog({ kind: "complete", sprint: sp })}>Complete sprint</button>}
            <button className="secondary" onClick={() => onDialog({ kind: "edit", sprint: sp })}>Edit</button>
            {sp.state === "planned" && <button className="secondary" onClick={() => void remove()}>Delete</button>}
          </div>
        )}
      </header>
      {sp?.state === "active" && <ScopeSummary scope={sp.scope} />}

      <SortableContext items={list.tickets.map((t) => `t-${t.id}`)} strategy={verticalListSortingStrategy}>
        <ul ref={setNodeRef} className="plain plan-list" aria-label={`${heading} tickets`}>
          {list.tickets.map((t) => (
            <PlanRow key={t.id} ticket={t} listId={list.id} editable={editable} sprints={sprints} onMove={onMove} onSaved={onChanged} onError={onError} project={project} />
          ))}
        </ul>
      </SortableContext>
      {list.tickets.length === 0 && (
        <p className="muted empty-list">
          {sp ? "No tickets yet. Drag some here from the backlog." : "The backlog is empty."}
        </p>
      )}
      {backlog && backlog.next_cursor != null && (
        <button className="secondary" disabled={loadingMore} onClick={onLoadMore}>
          {loadingMore ? "Loading..." : `Load more (${backlog.total - list.tickets.length} more)`}
        </button>
      )}
    </section>
  );
}

function PlanRow({
  ticket,
  listId,
  editable,
  sprints,
  onMove,
  onSaved,
  onError,
}: {
  ticket: Ticket;
  listId: string;
  editable: boolean;
  sprints: Sprint[];
  onMove: (t: Ticket, sprintId: number | null) => void;
  onSaved: () => void;
  onError: (text: string) => void;
  project: Project;
}) {
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({
    id: `t-${ticket.id}`,
    data: { ticket, list: listId },
    disabled: !editable,
  });
  const current = ticket.sprint?.id ?? null;
  return (
    <li
      ref={setNodeRef}
      data-ticket={ticket.key}
      style={{ transform: CSS.Transform.toString(transform), transition }}
      className={`plan-row${isDragging ? " dragging" : ""}`}
    >
      {editable ? (
        <button
          type="button"
          ref={setActivatorNodeRef}
          className="handle"
          aria-label={`Drag ${ticket.key} to reorder or move it`}
          {...attributes}
          {...listeners}
        >
          <span aria-hidden="true">⠿</span>
        </button>
      ) : (
        <span />
      )}
      <TicketLink ticketKey={ticket.key} className="tc-key">{ticket.key}</TicketLink>
      <span className="plan-title">
        <TicketLink ticketKey={ticket.key} className="plain-link">{ticket.title}</TicketLink>
        {ticket.parent_key && ticket.type !== "sub-task" && <span className="label">{ticket.parent_key}</span>}
        {ticket.type !== "story" && <span className="label">{ticket.type}</span>}
      </span>
      <StatusBadge status={ticket.status} />
      {ticket.assignee ? <Avatar user={ticket.assignee} small /> : <span className="avatar-gap" />}
      <PointsEditor ticket={ticket} editable={editable} onSaved={onSaved} onError={onError} />
      <span className="plan-scope"><ScopeBadge scope={ticket.scope_change} /></span>
      {editable ? (
        <select
          className="move-select"
          aria-label={`Move ${ticket.key} to`}
          value={current ?? ""}
          onChange={(e) => onMove(ticket, e.target.value ? Number(e.target.value) : null)}
        >
          <option value="">Backlog</option>
          {sprints.map((s) => (
            <option key={s.id} value={s.id}>{s.name}</option>
          ))}
        </select>
      ) : (
        <span />
      )}
    </li>
  );
}

/** Story points that can be changed in place (FR-25). */
function PointsEditor({ ticket, editable, onSaved, onError }: { ticket: Ticket; editable: boolean; onSaved: () => void; onError: (t: string) => void }) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(ticket.points === null ? "" : String(ticket.points));
  if (!editable) return <span className="points">{ticket.points ?? "–"}</span>;

  async function commit() {
    setEditing(false);
    const next = value.trim() === "" ? null : Number(value);
    if (next === ticket.points || (next !== null && Number.isNaN(next))) {
      setValue(ticket.points === null ? "" : String(ticket.points));
      return;
    }
    try {
      await api.updateTicket(ticket.key, { points: next }, null);
      onSaved();
    } catch (err) {
      onError(`${ticket.key}: ${errorMessage(err)}`);
      setValue(ticket.points === null ? "" : String(ticket.points));
    }
  }

  if (!editing) {
    return (
      <button
        type="button"
        className="points editable"
        aria-label={`Story points of ${ticket.key}: ${ticket.points ?? "not estimated"}. Change`}
        onClick={() => {
          setValue(ticket.points === null ? "" : String(ticket.points));
          setEditing(true);
        }}
      >
        {ticket.points ?? "–"}
      </button>
    );
  }
  return (
    <input
      type="number"
      min={0}
      max={1000}
      className="points-input"
      aria-label={`Story points of ${ticket.key}`}
      autoFocus
      value={value}
      onChange={(e) => setValue(e.target.value)}
      onBlur={() => void commit()}
      onKeyDown={(e) => {
        if (e.key === "Enter") (e.target as HTMLInputElement).blur();
        if (e.key === "Escape") {
          setValue(ticket.points === null ? "" : String(ticket.points));
          setEditing(false);
        }
      }}
    />
  );
}

/** Epics with their progress (FR-56); picking one filters the backlog to its work. */
function EpicPanel({ epics, selected, onSelect, error }: { epics: EpicProgress[]; selected: string | null; onSelect: (key: string | null) => void; error: string | null }) {
  return (
    <aside className="epic-panel card" aria-label="Epics">
      <h2>Epics</h2>
      <ErrorNote error={error} />
      {epics.length === 0 && <p className="muted small">No epics yet. Create a ticket of type epic to group work.</p>}
      <ul className="plain">
        <li>
          <button className={`epic-item${selected === null ? " selected" : ""}`} aria-pressed={selected === null} onClick={() => onSelect(null)}>
            All work
          </button>
        </li>
        {epics.map((e) => (
          <li key={e.key}>
            <button className={`epic-item${selected === e.key ? " selected" : ""}`} aria-pressed={selected === e.key} onClick={() => onSelect(e.key)}>
              <span className="epic-name"><span className="tc-key">{e.key}</span> {e.title}</span>
              <progress value={e.done_count} max={Math.max(e.total_count, 1)} aria-label={`${e.done_count} of ${e.total_count} tickets done`} />
              <span className="muted small">
                {e.done_count}/{e.total_count} done · {e.remaining_points} pts left
                {e.unestimated_count > 0 && ` · ${e.unestimated_count} unestimated`}
              </span>
            </button>
          </li>
        ))}
      </ul>
    </aside>
  );
}
