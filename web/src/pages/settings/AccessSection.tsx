import { useState } from "react";
import { api, canManage, type ProjectRole } from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, ScrollRegion, errorMessage, useLoad } from "../../ui";

const ROLES: ProjectRole[] = ["contributor", "maintainer", "project_admin"];
const roleLabel = (r: string) => r.replace("_", " ");

export function AccessSection() {
  const { project, users } = useProjectCtx();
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
        <ScrollRegion label="Project members">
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
        </ScrollRegion>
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
