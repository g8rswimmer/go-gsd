import { useEffect, useState, type FormEvent } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import {
  PRIORITIES,
  TICKET_TYPES,
  api,
  canEdit,
  canViewSettings,
  type Project,
  type Status,
  type Ticket,
  type User,
} from "../api";
import { ErrorNote, Field, Modal, PriorityMark, StatusBadge, errorMessage, useLoad } from "../ui";

export function ProjectPage() {
  const { key = "" } = useParams();
  const project = useLoad(() => api.project(key), [key]);
  const workflow = useLoad(() => api.workflow(key), [key]);
  const users = useLoad(() => api.users(), []);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<string | null>(null);
  const [refresh, setRefresh] = useState(0);

  if (project.error) return <main><ErrorNote error={project.error} /></main>;
  if (!project.data || !workflow.data || !users.data) return <main><p className="muted">Loading...</p></main>;
  const p = project.data;

  return (
    <main>
      <p className="crumbs"><Link to="/">Projects</Link> / {p.key}</p>
      <div className="page-head">
        <h1>
          {p.name} <span className="muted">({p.key})</span>
        </h1>
        <div className="actions">
          {canEdit(p) && (
            <button onClick={() => { setCreated(null); setCreating(true); }}>New ticket</button>
          )}
          {canViewSettings(p) && <Link className="button" to={`/p/${p.key}/settings`}>Settings</Link>}
        </div>
      </div>
      {!canEdit(p) && (
        <p className="muted">You can view this project but not change it. Ask a project admin for access.</p>
      )}
      {created && (
        <p role="status" className="ok">
          Created <Link to={`/t/${created}`}>{created}</Link>
        </p>
      )}

      <TicketSection project={p} statuses={workflow.data} users={users.data} refresh={refresh} />

      {creating && (
        <Modal title="New ticket" onClose={() => setCreating(false)}>
          <NewTicketForm
            project={p}
            users={users.data}
            onCancel={() => setCreating(false)}
            onCreated={(key) => {
              setCreating(false);
              setCreated(key);
              setRefresh((n) => n + 1);
            }}
          />
        </Modal>
      )}
    </main>
  );
}

function TicketSection({
  project,
  statuses,
  users,
  refresh,
}: {
  project: Project;
  statuses: Status[];
  users: User[];
  refresh: number;
}) {
  const [params, setParams] = useSearchParams();
  const query = params.toString();
  const list = useLoad(() => api.tickets(project.key, new URLSearchParams(query)), [project.key, query, refresh]);
  const [more, setMore] = useState<Ticket[]>([]);
  const [cursor, setCursor] = useState<number | null | undefined>(undefined);
  const [moreError, setMoreError] = useState<string | null>(null);

  // A new ticket (or any refresh) restarts pagination from the first page.
  useEffect(() => {
    setMore([]);
    setCursor(undefined);
  }, [refresh]);

  const shown = list.data ? [...list.data.items, ...more] : [];
  const nextCursor = cursor === undefined ? (list.data?.next_cursor ?? null) : cursor;

  function setFilter(name: string, value: string) {
    const next = new URLSearchParams(params);
    if (value) next.set(name, value);
    else next.delete(name);
    setMore([]);
    setCursor(undefined);
    setParams(next, { replace: true });
  }

  async function loadMore() {
    if (nextCursor == null) return;
    setMoreError(null);
    try {
      const q = new URLSearchParams(query);
      q.set("after", String(nextCursor));
      const page = await api.tickets(project.key, q);
      setMore((m) => [...m, ...page.items]);
      setCursor(page.next_cursor);
    } catch (err) {
      setMoreError(errorMessage(err));
    }
  }

  return (
    <section>
      <h2>Tickets</h2>
      <form className="row filters" onSubmit={(e) => e.preventDefault()} role="search">
        <Field label="Search">
          <input value={params.get("q") ?? ""} onChange={(e) => setFilter("q", e.target.value)} />
        </Field>
        <Field label="Status">
          <select value={params.get("status_id") ?? ""} onChange={(e) => setFilter("status_id", e.target.value)}>
            <option value="">Any</option>
            {statuses.map((s) => (
              <option key={s.id} value={s.id}>{s.name}</option>
            ))}
          </select>
        </Field>
        <Field label="Assignee">
          <select value={params.get("assignee_id") ?? ""} onChange={(e) => setFilter("assignee_id", e.target.value)}>
            <option value="">Anyone</option>
            {users.map((u) => (
              <option key={u.id} value={u.id}>{u.name}</option>
            ))}
          </select>
        </Field>
        <Field label="Type">
          <select value={params.get("type") ?? ""} onChange={(e) => setFilter("type", e.target.value)}>
            <option value="">Any</option>
            {TICKET_TYPES.map((t) => (
              <option key={t} value={t}>{t}</option>
            ))}
          </select>
        </Field>
        <Field label="Label">
          <input value={params.get("label") ?? ""} onChange={(e) => setFilter("label", e.target.value)} />
        </Field>
      </form>

      <ErrorNote error={list.error} />
      {list.loading && !list.data && <p className="muted">Loading...</p>}
      {list.data && shown.length === 0 && <p className="muted">No tickets match.</p>}
      {shown.length > 0 && (
        <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Key</th>
              <th>Title</th>
              <th>Type</th>
              <th>Stage</th>
              <th>Priority</th>
              <th>Assignee</th>
              <th>Pts</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((t) => (
              <tr key={t.id}>
                <td><Link to={`/t/${t.key}`}>{t.key}</Link></td>
                <td>
                  {t.title}
                  {t.labels.map((l) => (
                    <span key={l} className="label">{l}</span>
                  ))}
                </td>
                <td>{t.type}</td>
                <td><StatusBadge status={t.status} /></td>
                <td><PriorityMark priority={t.priority} /></td>
                <td>{t.assignee?.name ?? <span className="muted">Unassigned</span>}</td>
                <td>{t.points ?? ""}</td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
      )}
      {nextCursor != null && <button className="secondary" onClick={loadMore}>Load more</button>}
      <ErrorNote error={moreError} />
    </section>
  );
}

function NewTicketForm({
  project,
  users,
  onCancel,
  onCreated,
}: {
  project: Project;
  users: User[];
  onCancel: () => void;
  onCreated: (key: string) => void;
}) {
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [type, setType] = useState("task");
  const [priority, setPriority] = useState("medium");
  const [assignee, setAssignee] = useState("");
  const [points, setPoints] = useState("");
  const [labels, setLabels] = useState("");
  const [parent, setParent] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const t = await api.createTicket(project.key, {
        title,
        description,
        type,
        priority,
        assignee_id: assignee ? Number(assignee) : null,
        points: points === "" ? null : Number(points),
        labels: labels.split(",").map((l) => l.trim()).filter(Boolean),
        parent_key: parent.trim() || null,
      });
      onCreated(t.key);
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="stack">
      <Field label="Title">
        <input required maxLength={255} value={title} onChange={(e) => setTitle(e.target.value)} />
      </Field>
      <Field label="Description">
        <textarea rows={4} value={description} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <div className="row">
        <Field label="Type">
          <select value={type} onChange={(e) => setType(e.target.value)}>
            {TICKET_TYPES.map((t) => (<option key={t}>{t}</option>))}
          </select>
        </Field>
        <Field label="Priority">
          <select value={priority} onChange={(e) => setPriority(e.target.value)}>
            {PRIORITIES.map((p) => (<option key={p}>{p}</option>))}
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
        <Field label="Parent (for example GSD-1)">
          <input value={parent} onChange={(e) => setParent(e.target.value)} />
        </Field>
      </div>
      <ErrorNote error={error} />
      <div className="row">
        <button type="submit" disabled={busy}>{busy ? "Creating..." : "Create ticket"}</button>
        <button type="button" className="secondary" onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}
