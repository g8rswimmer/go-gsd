import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api, canManage, canViewSettings, type Project, type ProjectRole, type User } from "../api";
import { ErrorNote, Field, errorMessage, useLoad } from "../ui";

const ROLES: ProjectRole[] = ["contributor", "maintainer", "project_admin"];
const roleLabel = (r: string) => r.replace("_", " ");

export function ProjectSettings() {
  const { key = "" } = useParams();
  const project = useLoad(() => api.project(key), [key]);
  const users = useLoad(() => api.users(), []);

  if (project.error) return <main><ErrorNote error={project.error} /></main>;
  if (!project.data || !users.data) return <main><p className="muted">Loading...</p></main>;
  const p = project.data;

  return (
    <main>
      <p className="crumbs">
        <Link to="/">Projects</Link> / <Link to={`/p/${p.key}`}>{p.key}</Link> / Settings
      </p>
      <h1>
        {p.name} <span className="muted">settings</span>
      </h1>
      {canViewSettings(p) ? (
        <AccessSection project={p} users={users.data} />
      ) : (
        <p className="muted">
          Settings are available to project members and administrators. Ask a project admin for access.
        </p>
      )}
    </main>
  );
}

function AccessSection({ project, users }: { project: Project; users: User[] }) {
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
    <section aria-labelledby="access-heading">
      <h2 id="access-heading">Access</h2>
      <p className="muted">
        Everyone in the organization can view this project. These people can change it.
        {!manage && " Only project admins can change this list."}
      </p>
      <ErrorNote error={members.error} />
      {members.data && (
        <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Person</th>
              <th>Role</th>
              {manage && <th><span className="sr-only">Actions</span></th>}
            </tr>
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
                      {ROLES.map((r) => (<option key={r} value={r}>{roleLabel(r)}</option>))}
                    </select>
                  ) : (
                    roleLabel(m.role)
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
        </div>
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
              {ROLES.map((r) => (<option key={r} value={r}>{roleLabel(r)}</option>))}
            </select>
          </Field>
          <button type="submit">Add or change</button>
        </form>
      )}
      <ErrorNote error={error} />
    </section>
  );
}
