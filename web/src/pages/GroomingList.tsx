import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, canManageGrooming, type GroomingSession } from "../api";
import { useProjectCtx } from "../project";
import { ErrorNote, Field, Modal, ScrollRegion, errorMessage, fmtDate, useLoad } from "../ui";

export const groomingPath = (projectKey: string, id: number) => `/p/${projectKey}/grooming/${id}`;

export function GroomingStateBadge({ state }: { state: GroomingSession["state"] }) {
  const cls = state === "active" ? "cat-in_progress" : state === "closed" ? "cat-done" : "cat-todo";
  return <span className={`badge ${cls}`}>{state}</span>;
}

/** The grooming tab: a project's planning poker sessions, and a way to start one. */
export function GroomingList() {
  const { project, token } = useProjectCtx();
  const [creating, setCreating] = useState(false);
  const list = useLoad(() => api.groomingSessions(project.key), [project.key, token]);
  const manage = canManageGrooming(project);

  return (
    <section>
      <div className="planning-actions row">
        <h2>Grooming sessions</h2>
        {manage && <button onClick={() => setCreating(true)}>New session</button>}
      </div>
      <p className="muted">
        Estimate tickets together: queue the tickets, vote with planning poker cards, reveal, and write the agreed points
        onto the ticket.
      </p>
      <ErrorNote error={list.error} />
      {list.loading && !list.data && <p className="muted">Loading...</p>}
      {list.data && list.data.length === 0 && (
        <p className="empty-list muted">
          No sessions yet.{manage ? " Start one with New session." : " A maintainer can start one."}
        </p>
      )}
      {list.data && list.data.length > 0 && (
        <ScrollRegion label="Grooming sessions">
          <table>
            <thead>
              <tr>
                <th>Session</th>
                <th>State</th>
                <th>Facilitator</th>
                <th>Tickets</th>
                <th>Estimated</th>
                <th>Points</th>
                <th>Created</th>
              </tr>
            </thead>
            <tbody>
              {list.data.map((s) => (
                <tr key={s.id}>
                  <td><Link to={groomingPath(project.key, s.id)}>{s.name}</Link></td>
                  <td><GroomingStateBadge state={s.state} /></td>
                  <td>{s.facilitator.name}</td>
                  <td>{s.ticket_count}</td>
                  <td>{s.accepted_count} of {s.ticket_count}{s.skipped_count > 0 && <span className="muted"> ({s.skipped_count} skipped)</span>}</td>
                  <td>{s.accepted_points}</td>
                  <td>{fmtDate(s.created_at.slice(0, 10))}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      )}
      {creating && <NewSessionDialog projectKey={project.key} onClose={() => setCreating(false)} />}
    </section>
  );
}

function NewSessionDialog({ projectKey, onClose }: { projectKey: string; onClose: () => void }) {
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const navigate = useNavigate();

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      const s = await api.createGrooming(projectKey, name);
      navigate(groomingPath(projectKey, s.id));
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <Modal title="New grooming session" onClose={onClose}>
      <form onSubmit={submit} className="stack">
        <Field label="Name">
          <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} placeholder="Sprint 5 grooming" />
        </Field>
        <p className="muted">You will be the facilitator. Add tickets next, then start the session when everyone has joined.</p>
        <ErrorNote error={error} />
        <div className="row">
          <button type="submit">Create session</button>
          <button type="button" className="secondary" onClick={onClose}>Cancel</button>
        </div>
      </form>
    </Modal>
  );
}
