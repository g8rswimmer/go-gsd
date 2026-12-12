import { useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import {
  PRIORITIES,
  TICKET_TYPES,
  api,
  canDelete,
  canEdit,
  canMove,
  type Comment,
  type Component,
  type HistoryEvent,
  type Project,
  type Sprint,
  type Ticket,
  type User,
  type Workflow,
} from "../api";
import { useAuth } from "../auth";
import { TicketLink } from "../ticketLink";
import { LinkedWork } from "../components/LinkedWork";
import { Avatar, DueBadge, ErrorNote, Field, Modal, Person, Pin, PriorityMark, ScopeBadge, StatusBadge, Tabs, errorMessage, fmtDuration, fmtTime, useLoad } from "../ui";

const projectKeyOf = (ticketKey: string) => ticketKey.slice(0, ticketKey.lastIndexOf("-"));
const projectKey = projectKeyOf;

/** The full-page view of a ticket (/t/KEY). */
export function TicketPage() {
  const { key = "" } = useParams();
  const projectKey = projectKeyOf(key);
  const project = useLoad(() => api.project(projectKey), [projectKey]);
  const workflow = useLoad(() => api.workflow(projectKey), [projectKey]);
  const users = useLoad(() => api.users(), []);
  const components = useLoad(() => api.components(projectKey), [projectKey]);

  const error = project.error ?? workflow.error ?? users.error ?? components.error;
  if (error) {
    return (
      <main>
        <ErrorNote error={error} />
        <Link to={`/p/${projectKey}`}>Back to {projectKey}</Link>
      </main>
    );
  }
  if (!project.data || !workflow.data || !users.data || !components.data) {
    return <main><p className="muted">Loading...</p></main>;
  }
  return (
    <main className="wide">
      <TicketDetail
        key={key}
        variant="page"
        ticketKey={key}
        project={project.data}
        workflow={workflow.data}
        users={users.data}
        components={components.data}
      />
    </main>
  );
}

/**
 * A ticket with everything on it. As a page it fills the screen; as a modal it
 * opens over the board, backlog, or list the person came from, offers a link to
 * the full page, and tells that page when something changed so it can refresh.
 */
export function TicketDetail({
  ticketKey,
  variant,
  project,
  workflow,
  users,
  components,
  onClose,
  onChanged,
}: {
  ticketKey: string;
  variant: "page" | "modal";
  project: Project;
  workflow: Workflow;
  users: User[];
  components: Component[];
  onClose?: () => void;
  onChanged?: () => void;
}) {
  const ticket = useLoad(() => api.ticket(ticketKey), [ticketKey]);
  const comments = useLoad(() => api.comments(ticketKey), [ticketKey]);
  const history = useLoad(() => api.history(ticketKey), [ticketKey]);
  const sprints = useLoad(() => api.sprints(projectKey(ticketKey)), [ticketKey]);
  const [editing, setEditing] = useState(false);

  const refresh = () => {
    ticket.reload();
    comments.reload();
    history.reload();
    sprints.reload();
    onChanged?.();
  };
  const close = () => {
    if (editing && !window.confirm("Discard your unsaved changes?")) return;
    onClose?.();
  };

  if (variant === "page") {
    if (ticket.error) {
      return (
        <>
          <ErrorNote error={ticket.error} />
          <Link to={`/p/${projectKey(ticketKey)}`}>Back to {projectKey(ticketKey)}</Link>
        </>
      );
    }
    if (!ticket.data) return <p className="muted">Loading...</p>;
    return (
      <TicketView
        variant="page"
        ticket={ticket.data.data}
        etag={ticket.data.etag}
        project={project}
        workflow={workflow}
        users={users}
        components={components}
        sprints={sprints.data ?? []}
        comments={comments.data ?? []}
        commentsError={comments.error}
        history={history.data ?? []}
        historyError={history.error}
        editing={editing}
        setEditing={setEditing}
        onChange={refresh}
      />
    );
  }

  const title = ticket.data ? `${ticket.data.data.key} ${ticket.data.data.title}` : ticketKey;
  return (
    <Modal
      title={title}
      wide
      focusFirstField={false}
      onClose={close}
      actions={<Link to={`/t/${ticketKey}`} className="button">Open as a page</Link>}
    >
      {ticket.error && <ErrorNote error={ticket.error} />}
      {!ticket.data && !ticket.error && <p className="muted">Loading...</p>}
      {ticket.data && (
        <TicketView
          variant="modal"
          ticket={ticket.data.data}
          etag={ticket.data.etag}
          project={project}
          workflow={workflow}
          users={users}
          components={components}
          sprints={sprints.data ?? []}
          comments={comments.data ?? []}
          commentsError={comments.error}
          history={history.data ?? []}
          historyError={history.error}
          editing={editing}
          setEditing={setEditing}
          onChange={refresh}
          onDeleted={() => {
            onChanged?.();
            onClose?.();
          }}
        />
      )}
    </Modal>
  );
}

function describe(ev: HistoryEvent, users: User[], components: Component[]): string {
  const userName = (id?: string) => (id ? (users.find((u) => String(u.id) === id)?.name ?? `user ${id}`) : "nobody");
  const componentName = (id?: string) => (id ? (components.find((c) => String(c.id) === id)?.name ?? `component ${id}`) : "none");
  switch (ev.type) {
    case "created":
      return "created the ticket";
    case "comment_added":
      return "added a comment";
    case "scope_changed":
      if (ev.field === "added") return `added it to the sprint after the sprint started${ev.new_value ? ` (${ev.new_value} points)` : ""}`;
      if (ev.field === "removed") return `removed it from the sprint after the sprint started${ev.old_value ? ` (it was ${ev.old_value} points)` : ""}`;
      return `re-estimated it during the sprint from ${ev.old_value || "no"} to ${ev.new_value || "no"} points`;
    case "linked": {
      const [kind, ...rest] = (ev.field ?? "").split(" ");
      const what = kind === "pull_request" ? "pull request" : kind;
      const ref = rest.join(" ");
      return ev.old_value
        ? `saw ${what} ${ref} go from ${ev.old_value} to ${ev.new_value}`
        : `linked ${what} ${ref} (${ev.new_value})`;
    }
    case "status_changed":
      return ev.from_status ? `moved it from ${ev.from_status.name} to ${ev.to_status?.name}` : `set the stage to ${ev.to_status?.name}`;
    case "field_changed": {
      if (ev.field === "description") return "updated the description";
      if (ev.field === "sprint") return `moved it from ${ev.old_value || "the backlog"} to ${ev.new_value || "the backlog"}`;
      if (ev.field === "assignee") return `changed the assignee from ${userName(ev.old_value)} to ${userName(ev.new_value)}`;
      if (ev.field === "component") return `changed the component from ${componentName(ev.old_value)} to ${componentName(ev.new_value)}`;
      if (ev.field === "due_date") return `changed the due date from ${ev.old_value || "none"} to ${ev.new_value || "none"}`;
      if (ev.field === "checklist") return `updated the checklist (${ev.new_value})`;
      return `changed ${ev.field} from ${ev.old_value || "none"} to ${ev.new_value || "none"}`;
    }
  }
}

function TicketView(props: {
  variant: "page" | "modal";
  ticket: Ticket;
  etag: string | null;
  project: Project;
  workflow: Workflow;
  users: User[];
  components: Component[];
  sprints: Sprint[];
  comments: Comment[];
  commentsError: string | null;
  history: HistoryEvent[];
  historyError: string | null;
  editing: boolean;
  setEditing: (editing: boolean) => void;
  onChange: () => void;
  onDeleted?: () => void;
}) {
  const { ticket: t, project, workflow, users, components, editing, setEditing } = props;
  const { user: me } = useAuth();
  const navigate = useNavigate();
  const [error, setError] = useState<string | null>(null);
  const modal = props.variant === "modal";
  const editable = canEdit(project);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      props.onChange();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function remove() {
    if (!window.confirm(`Delete ${t.key}? Its comments and history are deleted too.`)) return;
    setError(null);
    try {
      await api.deleteTicket(t.key);
      if (props.onDeleted) props.onDeleted();
      else navigate(`/p/${t.project_key}`);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const commentsPanel = (
    <>
      <ErrorNote error={props.commentsError} />
      {props.comments.length === 0 && <p className="muted">No comments yet.</p>}
      <ul className="plain comments">
        {props.comments.map((c) => (
          <li key={c.id} className="comment">
            <Avatar user={c.author} />
            <div>
              <p className="meta"><strong>{c.author.name}</strong> · {fmtTime(c.created_at)}</p>
              <p className="prose">{c.body}</p>
            </div>
          </li>
        ))}
      </ul>
      {editable && <AddComment ticketKey={t.key} onAdded={props.onChange} />}
    </>
  );

  const historyPanel = (
    <>
      <ErrorNote error={props.historyError} />
      <ol className="plain history">
        {props.history.map((ev) => (
          <li key={ev.id}>
            <Avatar user={ev.actor} small />
            <span>
              <strong>{ev.actor.name}</strong> {describe(ev, users, components)} <span className="meta">· {fmtTime(ev.at)}</span>
            </span>
          </li>
        ))}
      </ol>
    </>
  );

  const toolbar = (
    <div className="toolbar" role="toolbar" aria-label="Ticket actions">
      {!modal && <span className="muted key">{t.key}</span>}
      {editable && !editing && (
        <button className="secondary" onClick={() => setEditing(true)}>Edit</button>
      )}
      {canDelete(project) && <button className="danger" onClick={remove}>Delete</button>}
    </div>
  );

  return (
    <>
      {modal ? toolbar : (
        <Pin level="head">
          <p className="crumbs">
            <Link to="/">Projects</Link> / <Link to={`/p/${t.project_key}`}>{t.project_key}</Link> / {t.key}
          </p>
          <h1>{t.title}</h1>
          {toolbar}
        </Pin>
      )}
      <ErrorNote error={error} />

      <div className="ticket-layout">
        <div className="ticket-main">
          {editing ? (
            <EditForm
              ticket={t}
              etag={props.etag}
              users={users}
              components={components}
              onCancel={() => setEditing(false)}
              onSaved={() => {
                setEditing(false);
                props.onChange();
              }}
            />
          ) : (
            <section className="card" aria-labelledby="description-heading">
              <h2 id="description-heading" className="section-title">Description</h2>
              {t.description ? <p className="prose">{t.description}</p> : <p className="muted">No description.</p>}
            </section>
          )}

          {!editing && (t.checklist.length > 0 || editable) && (
            <Checklist ticket={t} editable={editable} onChange={props.onChange} />
          )}

          {!editing && <LinkedWork ticketKey={t.key} refreshKey={props.history.length} />}

          <section aria-labelledby="activity-heading">
            <h2 id="activity-heading" className="section-title">Activity</h2>
            <Tabs
              label="Activity"
              tabs={[
                { id: "comments", label: `Comments (${props.comments.length})`, panel: commentsPanel },
                { id: "history", label: `History (${props.history.length})`, panel: historyPanel },
              ]}
            />
          </section>
        </div>

        <aside className="ticket-side" aria-label="Ticket information">
          {editable ? (
            <select
              aria-label="Status"
              className={`status-select cat-${t.status.category}`}
              value={t.status.id}
              onChange={(e) => run(() => api.transition(t.key, Number(e.target.value)))}
            >
              {workflow.statuses
                .filter((s) => canMove(workflow, t.status.id, s.id))
                .map((s) => (<option key={s.id} value={s.id}>{s.name}</option>))}
            </select>
          ) : (
            <StatusBadge status={t.status} />
          )}
          <p className="muted small in-stage" title={`In ${t.status.name} since ${new Date(t.status_since).toLocaleString()}`}>
            {t.resolved_at ? "Resolved" : `In ${t.status.name} for ${fmtDuration(t.status_since)}`}
          </p>

          <details className="panel" open>
            <summary>Details</summary>
            <dl className="details">
              <dt>Assignee</dt>
              <dd>
                {t.assignee ? <Person user={t.assignee} /> : <span className="muted">Unassigned</span>}
                {editable && me && t.assignee?.id !== me.id && (
                  <button className="link" onClick={() => run(() => api.updateTicket(t.key, { assignee_id: me.id }, props.etag))}>
                    Assign to me
                  </button>
                )}
              </dd>
              <dt>Reporter</dt><dd><Person user={t.reporter} /></dd>
              <dt>Type</dt><dd>{t.type}</dd>
              <dt>Priority</dt><dd><PriorityMark priority={t.priority} /> {t.priority}</dd>
              <dt>Story points</dt><dd>{t.points ?? <span className="muted">Not estimated</span>}</dd>
              <dt>Sprint</dt>
              <dd>
                {editable && t.sprint?.state !== "closed" ? (
                  <select
                    aria-label="Sprint"
                    value={t.sprint?.id ?? ""}
                    onChange={(e) => run(() => api.rankTicket(t.key, { sprint_id: e.target.value ? Number(e.target.value) : null }))}
                  >
                    <option value="">Backlog</option>
                    {props.sprints.filter((s) => s.state !== "closed").map((s) => (
                      <option key={s.id} value={s.id}>{s.name}{s.state === "active" ? " (active)" : ""}</option>
                    ))}
                  </select>
                ) : t.sprint ? (
                  <>{t.sprint.name}{t.sprint.state === "closed" && <span className="muted"> (completed)</span>}</>
                ) : (
                  <span className="muted">Backlog</span>
                )}
                <ScopeBadge scope={t.scope_change} />
              </dd>
              <dt>Component</dt><dd>{t.component?.name ?? <span className="muted">None</span>}</dd>
              <dt>Team</dt><dd>{t.team?.name ?? <span className="muted">None</span>}</dd>
              <dt>Due</dt><dd>{t.due_date ? <DueBadge ticket={t} /> : <span className="muted">No due date</span>}</dd>
              <dt>Parent</dt><dd>
                {t.parent_key ? (modal ? <TicketLink ticketKey={t.parent_key}>{t.parent_key}</TicketLink> : <Link to={`/t/${t.parent_key}`}>{t.parent_key}</Link>) : <span className="muted">None</span>}
              </dd>
              <dt>Labels</dt>
              <dd>{t.labels.length ? t.labels.map((l) => <span key={l} className="label first">{l}</span>) : <span className="muted">None</span>}</dd>
            </dl>
          </details>

          <details className="panel" open>
            <summary>Dates</summary>
            <dl className="details">
              <dt>Created</dt><dd>{fmtTime(t.created_at)}</dd>
              <dt>Updated</dt><dd>{fmtTime(t.updated_at)}</dd>
              {t.resolved_at && (<><dt>Resolved</dt><dd>{fmtTime(t.resolved_at)}</dd></>)}
            </dl>
          </details>
        </aside>
      </div>
    </>
  );
}

function EditForm(props: {
  ticket: Ticket;
  etag: string | null;
  users: User[];
  components: Component[];
  onCancel: () => void;
  onSaved: () => void;
}) {
  const { ticket: t, users, components } = props;
  const [title, setTitle] = useState(t.title);
  const [description, setDescription] = useState(t.description);
  const [type, setType] = useState<string>(t.type);
  const [priority, setPriority] = useState<string>(t.priority);
  const [assignee, setAssignee] = useState(t.assignee ? String(t.assignee.id) : "");
  const [points, setPoints] = useState(t.points == null ? "" : String(t.points));
  const [component, setComponent] = useState(t.component ? String(t.component.id) : "");
  const [due, setDue] = useState(t.due_date ?? "");
  const [labels, setLabels] = useState(t.labels.join(", "));
  const [parent, setParent] = useState(t.parent_key ?? "");
  const [error, setError] = useState<string | null>(null);

  async function save(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      await api.updateTicket(
        t.key,
        {
          title,
          description,
          type,
          priority,
          assignee_id: assignee ? Number(assignee) : null,
          points: points === "" ? null : Number(points),
          component_id: component ? Number(component) : null,
          due_date: due || null,
          labels: labels.split(",").map((l) => l.trim()).filter(Boolean),
          parent_key: parent.trim() || null,
        },
        props.etag,
      );
      props.onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <form onSubmit={save} className="card stack">
      <Field label="Title">
        <input required maxLength={255} value={title} onChange={(e) => setTitle(e.target.value)} />
      </Field>
      <Field label="Description">
        <textarea rows={6} value={description} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <div className="row">
        <Field label="Type">
          <select value={type} onChange={(e) => setType(e.target.value)}>
            {TICKET_TYPES.map((x) => (<option key={x}>{x}</option>))}
          </select>
        </Field>
        <Field label="Priority">
          <select value={priority} onChange={(e) => setPriority(e.target.value)}>
            {PRIORITIES.map((x) => (<option key={x}>{x}</option>))}
          </select>
        </Field>
        <Field label="Assignee">
          <select value={assignee} onChange={(e) => setAssignee(e.target.value)}>
            <option value="">Unassigned</option>
            {users.map((u) => (<option key={u.id} value={u.id}>{u.name}</option>))}
          </select>
        </Field>
        <Field label="Story points">
          <input type="number" min={0} max={1000} value={points} onChange={(e) => setPoints(e.target.value)} />
        </Field>
      </div>
      <div className="row">
        <Field label="Component">
          <select value={component} onChange={(e) => setComponent(e.target.value)}>
            <option value="">None</option>
            {components.map((c) => (
              <option key={c.id} value={c.id}>{c.name}{c.owner_team ? ` (${c.owner_team.name})` : ""}</option>
            ))}
          </select>
        </Field>
        <Field label="Due date">
          <input type="date" value={due} onChange={(e) => setDue(e.target.value)} />
        </Field>
      </div>
      <div className="row">
        <Field label="Labels (comma separated)">
          <input value={labels} onChange={(e) => setLabels(e.target.value)} />
        </Field>
        <Field label="Parent">
          <input value={parent} onChange={(e) => setParent(e.target.value)} />
        </Field>
      </div>
      <ErrorNote error={error} />
      <div className="row">
        <button type="submit">Save</button>
        <button type="button" className="secondary" onClick={props.onCancel}>Cancel</button>
      </div>
    </form>
  );
}

function AddComment({ ticketKey, onAdded }: { ticketKey: string; onAdded: () => void }) {
  const [body, setBody] = useState("");
  const [error, setError] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      await api.addComment(ticketKey, body);
      setBody("");
      onAdded();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <form onSubmit={submit} className="stack composer">
      <Field label="Add a comment">
        <textarea rows={3} required value={body} onChange={(e) => setBody(e.target.value)} />
      </Field>
      <p className="muted small">Mention someone with @name, the part of their email before the @ (for example @bob), to notify them.</p>
      <ErrorNote error={error} />
      <button type="submit">Comment</button>
    </form>
  );
}

function Checklist({ ticket, editable, onChange }: { ticket: Ticket; editable: boolean; onChange: () => void }) {
  const total = ticket.checklist.length;
  const done = ticket.checklist.filter((i) => i.done).length;
  const [text, setText] = useState("");
  const [error, setError] = useState<string | null>(null);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      onChange();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section className="card" aria-labelledby="checklist-heading">
      <h2 id="checklist-heading" className="section-title">
        Checklist {total > 0 && <span className="muted">({done} of {total} done)</span>}
      </h2>
      {total > 0 && <progress value={done} max={total} aria-label="Checklist progress" />}
      {total === 0 && <p className="muted">No steps yet.</p>}
      <ul className="plain checklist">
        {ticket.checklist.map((i) => (
          <li key={i.id}>
            <label className="check">
              <input
                type="checkbox"
                checked={i.done}
                disabled={!editable}
                onChange={(e) => run(() => api.updateChecklistItem(ticket.key, i.id, { done: e.target.checked }))}
              />
              <span className={i.done ? "step-done" : ""}>{i.text}</span>
            </label>
            {editable && (
              <button className="secondary icon" aria-label={`Remove step: ${i.text}`} onClick={() => run(() => api.deleteChecklistItem(ticket.key, i.id))}>
                ×
              </button>
            )}
          </li>
        ))}
      </ul>
      {editable && (
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault();
            if (text.trim()) void run(async () => { await api.addChecklistItem(ticket.key, text.trim()); setText(""); });
          }}
        >
          <Field label="Add a step">
            <input value={text} maxLength={200} onChange={(e) => setText(e.target.value)} />
          </Field>
          <button type="submit" className="secondary">Add step</button>
        </form>
      )}
      <ErrorNote error={error} />
    </section>
  );
}
