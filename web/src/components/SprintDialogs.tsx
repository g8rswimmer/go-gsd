import { useState, type FormEvent } from "react";
import { api, type Project, type Sprint } from "../api";
import { ErrorNote, Field, Modal, errorMessage, todayLocal } from "../ui";

const addDays = (date: string, n: number) => {
  const [y, m, d] = date.split("-").map(Number);
  const t = new Date(Date.UTC(y, m - 1, d + n));
  return t.toISOString().slice(0, 10);
};

/** Create a sprint, or edit a planned or active one. */
export function SprintFormDialog({
  project,
  sprint,
  onClose,
  onSaved,
}: {
  project: Project;
  sprint?: Sprint;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState(sprint?.name ?? "");
  const [goal, setGoal] = useState(sprint?.goal ?? "");
  const [starts, setStarts] = useState(sprint?.starts_on ?? "");
  const [ends, setEnds] = useState(sprint?.ends_on ?? "");
  const [error, setError] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      const body = { name, goal, starts_on: starts || null, ends_on: ends || null };
      if (sprint) await api.updateSprint(sprint.id, body);
      else await api.createSprint(project.key, body);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <Modal title={sprint ? `Edit ${sprint.name}` : "New sprint"} onClose={onClose}>
      <form onSubmit={submit} className="stack">
        <Field label="Name">
          <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Goal">
          <textarea rows={2} value={goal} onChange={(e) => setGoal(e.target.value)} />
        </Field>
        <div className="row">
          <Field label="Starts">
            <input type="date" value={starts} onChange={(e) => setStarts(e.target.value)} />
          </Field>
          <Field label="Ends">
            <input type="date" value={ends} min={starts || undefined} onChange={(e) => setEnds(e.target.value)} />
          </Field>
        </div>
        <ErrorNote error={error} />
        <div className="row">
          <button type="submit">{sprint ? "Save sprint" : "Create sprint"}</button>
          <button type="button" className="secondary" onClick={onClose}>Cancel</button>
        </div>
      </form>
    </Modal>
  );
}

/** Start a planned sprint: confirm the dates and what it commits to. */
export function StartSprintDialog({
  sprint,
  onClose,
  onStarted,
}: {
  sprint: Sprint;
  onClose: () => void;
  onStarted: () => void;
}) {
  const today = todayLocal();
  const [starts, setStarts] = useState(sprint.starts_on ?? today);
  const [ends, setEnds] = useState(sprint.ends_on ?? addDays(sprint.starts_on ?? today, 13));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await api.startSprint(sprint.id, { starts_on: starts, ends_on: ends });
      onStarted();
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  }

  return (
    <Modal title={`Start ${sprint.name}`} onClose={onClose}>
      <form onSubmit={submit} className="stack">
        <p>
          This sprint will commit to <strong>{sprint.ticket_count}</strong> {sprint.ticket_count === 1 ? "ticket" : "tickets"} and{" "}
          <strong>{sprint.points}</strong> points. Tickets added or re-estimated after it starts are allowed, but flagged as scope changes.
        </p>
        {sprint.ticket_count === 0 && <p className="muted">The sprint is empty. You can still start it and add tickets later.</p>}
        <div className="row">
          <Field label="Starts">
            <input type="date" required value={starts} onChange={(e) => setStarts(e.target.value)} />
          </Field>
          <Field label="Ends">
            <input type="date" required value={ends} min={starts} onChange={(e) => setEnds(e.target.value)} />
          </Field>
        </div>
        <ErrorNote error={error} />
        <div className="row">
          <button type="submit" disabled={busy}>{busy ? "Starting..." : "Start sprint"}</button>
          <button type="button" className="secondary" onClick={onClose}>Cancel</button>
        </div>
      </form>
    </Modal>
  );
}
