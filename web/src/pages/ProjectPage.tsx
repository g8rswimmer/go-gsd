import { useState, type FormEvent } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import {
  PRIORITIES,
  TICKET_TYPES,
  api,
  canEdit,
  canManage,
  type Project,
  type ProjectRole,
  type Status,
  type Ticket,
  type User,
} from "../api";
import { ErrorNote, Field, PriorityMark, StatusBadge, errorMessage, useLoad } from "../ui";

export function ProjectPage() {
  const { key = "" } = useParams();
  const project = useLoad(() => api.project(key), [key]);
  const workflow = useLoad(() => api.workflow(key), [key]);
  const users = useLoad(() => api.users(), []);

  if (project.error) return <main><ErrorNote error={project.error} /></main>;
  if (!project.data || !workflow.data || !users.data) return <main><p className="muted">Loading...</p></main>;

  return (
    <main>
      <p className="crumbs"><Link to="/">Projects</Link> / {project.data.key}</p>
      <h1>
        {project.data.name} <span className="muted">({project.data.key})</span>
      </h1>
      <TicketSection project={project.data} statuses={workflow.data} users={users.data} />
      <MembersSection project={project.data} users={users.data} />
    </main>
  );
}

function TicketSection({ project, statuses, users }: { project: Project; statuses: Status[]; users: User[] }) {
  const [params, setParams] = useSearchParams();
  const query = params.toString();
  const list = useLoad(() => api.tickets(project.key, new URLSearchParams(query)), [project.key, query]);
  const [more, setMore] = useState<Ticket[]>([]);
  const [cursor, setCursor] = useState<number | null | undefined>(undefined);
  const [moreError, setMoreError] = useState<string | null>(null);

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
      )}
      {nextCursor != null && <button className="secondary" onClick={loadMore}>Load more</button>}
      <ErrorNote error={moreError} />

      {canEdit(project) ? (
        <NewTicket project={project} statuses={statuses} users={users} onCreated={() => { setMore([]); setCursor(undefined); list.reload(); }} />
      ) : (
        <p className="muted notice">You can view this project but not change it. Ask a project admin for access.</p>
      )}
    </section>
  );
}

function NewTicket({ project, users, onCreated }: { project: Project; statuses: Status[]; users: User[]; onCreated: () => void }) {
  const [title, setTitle] = useState("");
  const [type, setType] = useState("task");
  const [priority, setPriority] = useState("medium");
  const [assignee, setAssignee] = useState("");
  const [points, setPoints] = useState("");
  const [labels, setLabels] = useState("");
  const [parent, setParent] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [created, setCreated] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setCreated(null);
    try {
      const t = await api.createTicket(project.key, {
        title,
        type,
        priority,
        assignee_id: assignee ? Number(assignee) : null,
        points: points === "" ? null : Number(points),
        labels: labels.split(",").map((l) => l.trim()).filter(Boolean),
        parent_key: parent.trim() || null,
      });
      setCreated(t.key);
      setTitle("");
      setPoints("");
      setLabels("");
      setParent("");
      onCreated();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <>
      <h2>New ticket</h2>
      <form onSubmit={submit} className="card stack">
        <Field label="Title">
          <input required maxLength={255} value={title} onChange={(e) => setTitle(e.target.value)} />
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
        {created && <p role="status" className="ok">Created <Link to={`/t/${created}`}>{created}</Link></p>}
        <button type="submit">Create ticket</button>
      </form>
    </>
  );
}

const ROLES: ProjectRole[] = ["contributor", "maintainer", "project_admin"];

function MembersSection({ project, users }: { project: Project; users: User[] }) {
  const members = useLoad(() => api.members(project.key), [project.key]);
  const [userId, setUserId] = useState("");
  const [role, setRole] = useState<ProjectRole>("contributor");
  const [error, setError] = useState<string | null>(null);
  const manage = canManage(project);

  async function run(action: () => Promise<void>) {
    setError(null);
    try {
      await action();
      members.reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section>
      <h2>Access</h2>
      <p className="muted">Everyone in the organization can view this project. These people can change it.</p>
      <ErrorNote error={members.error} />
      {members.data && (
        <table>
          <thead>
            <tr><th>Person</th><th>Role</th>{manage && <th><span className="sr-only">Actions</span></th>}</tr>
          </thead>
          <tbody>
            {members.data.map((m) => (
              <tr key={m.user.id}>
                <td>{m.user.name} <span className="muted">{m.email}</span></td>
                <td>
                  {manage ? (
                    <select
                      aria-label={`Role of ${m.user.name}`}
                      value={m.role}
                      onChange={(e) => run(() => api.setMember(project.key, m.user.id, e.target.value as ProjectRole))}
                    >
                      {ROLES.map((r) => (<option key={r} value={r}>{r.replace("_", " ")}</option>))}
                    </select>
                  ) : (
                    m.role.replace("_", " ")
                  )}
                </td>
                {manage && (
                  <td>
                    <button className="secondary" onClick={() => run(() => api.removeMember(project.key, m.user.id))}>
                      Remove
                    </button>
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {manage && (
        <form
          className="row card"
          onSubmit={(e) => {
            e.preventDefault();
            if (userId) void run(() => api.setMember(project.key, Number(userId), role));
          }}
        >
          <Field label="Person">
            <select value={userId} onChange={(e) => setUserId(e.target.value)} required>
              <option value="">Choose...</option>
              {users.map((u) => (<option key={u.id} value={u.id}>{u.name}</option>))}
            </select>
          </Field>
          <Field label="Role">
            <select value={role} onChange={(e) => setRole(e.target.value as ProjectRole)}>
              {ROLES.map((r) => (<option key={r} value={r}>{r.replace("_", " ")}</option>))}
            </select>
          </Field>
          <button type="submit">Add or change</button>
        </form>
      )}
      <ErrorNote error={error} />
    </section>
  );
}
