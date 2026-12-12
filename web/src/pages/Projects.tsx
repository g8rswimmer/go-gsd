import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api } from "../api";
import { ErrorNote, Field, ScrollRegion, errorMessage, useLoad, Pin } from "../ui";

const roleLabel = (r: string) => (r === "project_admin" ? "project admin" : r);

export function Projects() {
  const projects = useLoad(() => api.projects(), []);
  const navigate = useNavigate();
  const [key, setKey] = useState("");
  const [name, setName] = useState("");
  const [method, setMethod] = useState<"kanban" | "scrum">("kanban");
  const [error, setError] = useState<string | null>(null);

  async function create(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      const p = await api.createProject(key, name, method);
      navigate(`/p/${p.key}`);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <main>
      <Pin level="head"><h1>Projects</h1></Pin>
      <ErrorNote error={projects.error} />
      {projects.loading && <p className="muted">Loading...</p>}
      {projects.data && projects.data.length === 0 && <p className="muted">No projects yet. Create the first one below.</p>}
      {projects.data && projects.data.length > 0 && (
        <ScrollRegion label="Projects">
        <table>
          <thead>
            <tr>
              <th>Key</th>
              <th>Name</th>
              <th>Your access</th>
            </tr>
          </thead>
          <tbody>
            {projects.data.map((p) => (
              <tr key={p.id}>
                <td>
                  <Link to={`/p/${p.key}`}>{p.key}</Link>
                </td>
                <td>{p.name}</td>
                <td>{roleLabel(p.your_role)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        </ScrollRegion>
      )}

      <h2>New project</h2>
      <p className="muted">You become the project admin. The key becomes the prefix of ticket IDs, such as GSD-42.</p>
      <form onSubmit={create} className="card row">
        <Field label="Key">
          <input
            required
            pattern="[A-Z][A-Z0-9]{1,9}"
            title="2-10 uppercase letters or digits, starting with a letter"
            value={key}
            onChange={(e) => setKey(e.target.value.toUpperCase())}
            maxLength={10}
          />
        </Field>
        <Field label="Name">
          <input required value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
        </Field>
        <fieldset className="choices inline">
          <legend>Way of working</legend>
          <label className="check">
            <input type="radio" name="method" checked={method === "kanban"} onChange={() => setMethod("kanban")} />
            Kanban (continuous flow)
          </label>
          <label className="check">
            <input type="radio" name="method" checked={method === "scrum"} onChange={() => setMethod("scrum")} />
            Scrum (sprints)
          </label>
        </fieldset>
        <button type="submit">Create project</button>
      </form>
      <ErrorNote error={error} />
    </main>
  );
}
