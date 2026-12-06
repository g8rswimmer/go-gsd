import { useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import {
  PRIORITIES,
  TICKET_TYPES,
  api,
  canDelete,
  canEdit,
  type HistoryEvent,
  type Project,
  type Status,
  type Ticket,
  type User,
} from "../api";
import { ErrorNote, Field, PriorityMark, StatusBadge, errorMessage, fmtTime, useLoad } from "../ui";

const projectKeyOf = (ticketKey: string) => ticketKey.slice(0, ticketKey.lastIndexOf("-"));

export function TicketPage() {
  const { key = "" } = useParams();
  const projectKey = projectKeyOf(key);
  const ticket = useLoad(() => api.ticket(key), [key]);
  const project = useLoad(() => api.project(projectKey), [projectKey]);
  const workflow = useLoad(() => api.workflow(projectKey), [projectKey]);
  const users = useLoad(() => api.users(), []);
  const comments = useLoad(() => api.comments(key), [key]);
  const history = useLoad(() => api.history(key), [key]);

  const refresh = () => {
    ticket.reload();
    comments.reload();
    history.reload();
  };

  if (ticket.error) {
    return (
      <main>
        <ErrorNote error={ticket.error} />
        <Link to={`/p/${projectKey}`}>Back to {projectKey}</Link>
      </main>
    );
  }
  if (!ticket.data || !project.data || !workflow.data || !users.data) {
    return <main><p className="muted">Loading...</p></main>;
  }

  const userList = users.data;
  return (
    <main>
      <TicketView
        ticket={ticket.data.data}
        etag={ticket.data.etag}
        project={project.data}
        statuses={workflow.data}
        users={userList}
        onChange={refresh}
      />
      <section>
        <h2>Comments</h2>
        <ErrorNote error={comments.error} />
        {comments.data?.length === 0 && <p className="muted">No comments yet.</p>}
        <ul className="plain">
          {comments.data?.map((c) => (
            <li key={c.id} className="card">
              <p className="meta"><strong>{c.author.name}</strong> · {fmtTime(c.created_at)}</p>
              <p className="prose">{c.body}</p>
            </li>
          ))}
        </ul>
        {canEdit(project.data) && <AddComment ticketKey={key} onAdded={refresh} />}
      </section>
      <section>
        <h2>History</h2>
        <ErrorNote error={history.error} />
        <ol className="plain history">
          {history.data?.map((ev) => (
            <li key={ev.id}>
              <span className="meta">{fmtTime(ev.at)}</span> <strong>{ev.actor.name}</strong>{" "}
              {describe(ev, userList)}
            </li>
          ))}
        </ol>
      </section>
    </main>
  );
}

function describe(ev: HistoryEvent, users: User[]): string {
  const userName = (id?: string) => (id ? (users.find((u) => String(u.id) === id)?.name ?? `user ${id}`) : "nobody");
  switch (ev.type) {
    case "created":
      return "created the ticket";
    case "comment_added":
      return "added a comment";
    case "status_changed":
      return ev.from_status ? `moved it from ${ev.from_status.name} to ${ev.to_status?.name}` : `set the stage to ${ev.to_status?.name}`;
    case "field_changed": {
      if (ev.field === "description") return "updated the description";
      if (ev.field === "assignee") return `changed the assignee from ${userName(ev.old_value)} to ${userName(ev.new_value)}`;
      return `changed ${ev.field} from ${ev.old_value || "none"} to ${ev.new_value || "none"}`;
    }
  }
}

function TicketView(props: {
  ticket: Ticket;
  etag: string | null;
  project: Project;
  statuses: Status[];
  users: User[];
  onChange: () => void;
}) {
  const { ticket: t, project, statuses, users } = props;
  const navigate = useNavigate();
  const [editing, setEditing] = useState(false);
  const [error, setError] = useState<string | null>(null);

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
      navigate(`/p/${t.project_key}`);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <>
      <p className="crumbs">
        <Link to="/">Projects</Link> / <Link to={`/p/${t.project_key}`}>{t.project_key}</Link> / {t.key}
      </p>
      <h1>
        <span className="muted">{t.key}</span> {t.title}
      </h1>
      <div className="row stage">
        <StatusBadge status={t.status} />
        {canEdit(project) && (
          <Field label="Move to">
            <select
              value={t.status.id}
              onChange={(e) => run(() => api.transition(t.key, Number(e.target.value)))}
            >
              {statuses.map((s) => (<option key={s.id} value={s.id}>{s.name}</option>))}
            </select>
          </Field>
        )}
        {canEdit(project) && !editing && (
          <button className="secondary" onClick={() => setEditing(true)}>Edit</button>
        )}
        {canDelete(project) && <button className="danger" onClick={remove}>Delete</button>}
      </div>
      <ErrorNote error={error} />

      {editing ? (
        <EditForm
          {...props}
          onCancel={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            props.onChange();
          }}
          users={users}
        />
      ) : (
        <>
          <dl className="details">
            <dt>Type</dt><dd>{t.type}</dd>
            <dt>Priority</dt><dd><PriorityMark priority={t.priority} /> {t.priority}</dd>
            <dt>Assignee</dt><dd>{t.assignee?.name ?? <span className="muted">Unassigned</span>}</dd>
            <dt>Reporter</dt><dd>{t.reporter.name}</dd>
            <dt>Story points</dt><dd>{t.points ?? <span className="muted">Not estimated</span>}</dd>
            <dt>Parent</dt><dd>{t.parent_key ? <Link to={`/t/${t.parent_key}`}>{t.parent_key}</Link> : <span className="muted">None</span>}</dd>
            <dt>Labels</dt>
            <dd>{t.labels.length ? t.labels.map((l) => <span key={l} className="label">{l}</span>) : <span className="muted">None</span>}</dd>
            <dt>Created</dt><dd>{fmtTime(t.created_at)}</dd>
            <dt>Updated</dt><dd>{fmtTime(t.updated_at)}</dd>
            {t.resolved_at && (<><dt>Resolved</dt><dd>{fmtTime(t.resolved_at)}</dd></>)}
          </dl>
          <h2>Description</h2>
          {t.description ? <p className="prose">{t.description}</p> : <p className="muted">No description.</p>}
        </>
      )}
    </>
  );
}

function EditForm(props: {
  ticket: Ticket;
  etag: string | null;
  users: User[];
  onCancel: () => void;
  onSaved: () => void;
}) {
  const { ticket: t, users } = props;
  const [title, setTitle] = useState(t.title);
  const [description, setDescription] = useState(t.description);
  const [type, setType] = useState<string>(t.type);
  const [priority, setPriority] = useState<string>(t.priority);
  const [assignee, setAssignee] = useState(t.assignee ? String(t.assignee.id) : "");
  const [points, setPoints] = useState(t.points == null ? "" : String(t.points));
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
    <form onSubmit={submit} className="stack">
      <Field label="Add a comment">
        <textarea rows={3} required value={body} onChange={(e) => setBody(e.target.value)} />
      </Field>
      <ErrorNote error={error} />
      <button type="submit">Comment</button>
    </form>
  );
}
