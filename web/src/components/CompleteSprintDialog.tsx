import { useState, type FormEvent } from "react";
import { api, type CompleteDestination, type Project, type Sprint } from "../api";
import { ErrorNote, Field, Modal, StatusBadge, errorMessage, useLoad } from "../ui";

/** The next name in a series: "Sprint 2" -> "Sprint 3"; anything else gets " 2". */
export function nextSprintName(name: string): string {
  const m = name.match(/^(.*?)(\d+)\s*$/);
  return m ? `${m[1]}${Number(m[2]) + 1}` : `${name} 2`;
}

/**
 * Completing a sprint (FR-54): shows how it went and asks where its unfinished
 * tickets should go: the backlog, a planned sprint, or a new sprint.
 */
export function CompleteSprintDialog({
  sprint,
  project,
  onClose,
  onCompleted,
}: {
  sprint: Sprint;
  project: Project;
  onClose: () => void;
  onCompleted: () => void;
}) {
  const tickets = useLoad(
    () => api.tickets(project.key, new URLSearchParams({ sprint_id: String(sprint.id), limit: "200" })).then((r) => r.items),
    [sprint.id],
  );
  const sprints = useLoad(() => api.sprints(project.key), [project.key]);
  const planned = sprints.data?.filter((s) => s.state === "planned") ?? [];
  const unfinished = tickets.data?.filter((t) => t.status.category !== "done") ?? [];

  const [destination, setDestination] = useState<"backlog" | "sprint" | "new_sprint">("backlog");
  const [sprintId, setSprintId] = useState("");
  const [newName, setNewName] = useState(nextSprintName(sprint.name));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    let body: CompleteDestination;
    if (destination === "sprint") {
      if (!sprintId) {
        setError("Choose which sprint the unfinished tickets move to.");
        return;
      }
      body = { destination, sprint_id: Number(sprintId) };
    } else if (destination === "new_sprint") {
      body = { destination, new_sprint: { name: newName.trim() } };
    } else {
      body = { destination };
    }
    setBusy(true);
    try {
      await api.completeSprint(sprint.id, body);
      onCompleted();
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  }

  return (
    <Modal title={`Complete ${sprint.name}`} onClose={onClose}>
      <form onSubmit={submit} className="stack">
        <p>
          <strong>{sprint.done_count}</strong> of {sprint.ticket_count} tickets are done ({sprint.done_points} of {sprint.points} points).
        </p>
        {tickets.data && unfinished.length > 0 && (
          <>
            <p className="muted">{unfinished.length} unfinished {unfinished.length === 1 ? "ticket" : "tickets"} will leave the sprint:</p>
            <ul className="plain unfinished">
              {unfinished.map((t) => (
                <li key={t.id}>
                  <span className="tc-key">{t.key}</span> {t.title} <StatusBadge status={t.status} />
                </li>
              ))}
            </ul>
          </>
        )}
        {tickets.data && unfinished.length === 0 && <p className="muted">Everything is done. Nothing needs to move.</p>}
        {unfinished.length > 0 && (
          <fieldset className="choices">
            <legend>Move the unfinished tickets to</legend>
            <label className="check">
              <input type="radio" name="destination" checked={destination === "backlog"} onChange={() => setDestination("backlog")} />
              The backlog
            </label>
            <label className="check">
              <input
                type="radio"
                name="destination"
                checked={destination === "sprint"}
                disabled={planned.length === 0}
                onChange={() => setDestination("sprint")}
              />
              A planned sprint{planned.length === 0 && <span className="muted"> (none yet)</span>}
            </label>
            {destination === "sprint" && (
              <Field label="Sprint">
                <select value={sprintId} onChange={(e) => setSprintId(e.target.value)} required>
                  <option value="">Choose...</option>
                  {planned.map((s) => (<option key={s.id} value={s.id}>{s.name}</option>))}
                </select>
              </Field>
            )}
            <label className="check">
              <input type="radio" name="destination" checked={destination === "new_sprint"} onChange={() => setDestination("new_sprint")} />
              A new sprint
            </label>
            {destination === "new_sprint" && (
              <Field label="New sprint name">
                <input required maxLength={100} value={newName} onChange={(e) => setNewName(e.target.value)} />
              </Field>
            )}
          </fieldset>
        )}
        <p className="muted small">Finished tickets stay with {sprint.name} as its history.</p>
        <ErrorNote error={error ?? tickets.error ?? sprints.error} />
        <div className="row">
          <button type="submit" disabled={busy || !tickets.data}>{busy ? "Completing..." : "Complete sprint"}</button>
          <button type="button" className="secondary" onClick={onClose}>Cancel</button>
        </div>
      </form>
    </Modal>
  );
}
