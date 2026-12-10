import { useState } from "react";
import { Link } from "react-router-dom";
import { canManageSprints, type Project, type ScopeChange, type Sprint } from "../api";
import { fmtDate, todayLocal } from "../ui";
import { CompleteSprintDialog } from "./CompleteSprintDialog";

const plural = (n: number, one: string, many = one + "s") => `${n} ${n === 1 ? one : many}`;
const signed = (n: number) => (n > 0 ? `+${n}` : n < 0 ? `−${Math.abs(n)}` : "0");

/** Whole days from today (the viewer's date) to a YYYY-MM-DD date; negative when it has passed. */
export function daysUntil(date: string, today = todayLocal()): number {
  const day = (d: string) => {
    const [y, m, dd] = d.split("-").map(Number);
    return Date.UTC(y, m - 1, dd);
  };
  return Math.round((day(date) - day(today)) / 86_400_000);
}

export function sprintDates(sp: Sprint): string {
  if (!sp.starts_on && !sp.ends_on) return "No dates set";
  return `${sp.starts_on ? fmtDate(sp.starts_on) : "?"} – ${sp.ends_on ? fmtDate(sp.ends_on) : "?"}`;
}

/** What changed in a sprint's scope after it started (FR-64), in words. */
export function ScopeSummary({ scope }: { scope: ScopeChange }) {
  const parts: string[] = [];
  if (scope.added_count) parts.push(`${plural(scope.added_count, "ticket")} added (${signed(scope.added_points)} points)`);
  if (scope.removed_count) parts.push(`${plural(scope.removed_count, "ticket")} removed (${signed(-scope.removed_points)} points)`);
  if (scope.changed_count) parts.push(`${plural(scope.changed_count, "ticket")} re-estimated (${signed(scope.changed_delta)} points)`);
  if (parts.length === 0) return null;
  return (
    <p className="scope-banner" role="note">
      <span aria-hidden="true">△ </span>
      <strong>Scope changed since the sprint started:</strong> {parts.join(" · ")}
    </p>
  );
}

/** The running sprint: goal, dates, progress, and what changed in its scope. */
export function SprintHeader({ sprint, project, onChanged }: { sprint: Sprint; project: Project; onChanged: () => void }) {
  const [completing, setCompleting] = useState(false);
  const left = sprint.ends_on ? daysUntil(sprint.ends_on) : null;
  const timing =
    left === null ? null : left > 0 ? `${plural(left, "day")} left` : left === 0 ? "Ends today" : `${plural(-left, "day")} over`;
  return (
    <section className="sprint-header card" aria-label={`Sprint ${sprint.name}`}>
      <div className="sprint-title">
        <h2>{sprint.name}</h2>
        <span className="badge cat-in_progress">Active</span>
        <span className="muted">{sprintDates(sprint)}</span>
        {timing && <span className={left !== null && left < 0 ? "due overdue" : "muted"}>{timing}</span>}
        <span className="spacer" />
        <Link to={`/p/${project.key}/backlog`} className="button">Plan the next sprint</Link>
        <Link to={`/p/${project.key}/retros?sprint=${sprint.id}`} className="button">Retro</Link>
        {canManageSprints(project) && <button onClick={() => setCompleting(true)}>Complete sprint</button>}
      </div>
      {sprint.goal && <p className="prose">{sprint.goal}</p>}
      <div className="sprint-progress">
        <progress value={sprint.done_points} max={Math.max(sprint.points, 1)} aria-label="Points done" />
        <span>
          <strong>{sprint.done_points}</strong> of {sprint.points} points done · {sprint.done_count} of {plural(sprint.ticket_count, "ticket")}
          {sprint.committed_points !== null && <span className="muted"> · committed {sprint.committed_points} points at the start</span>}
        </span>
      </div>
      <ScopeSummary scope={sprint.scope} />
      {completing && (
        <CompleteSprintDialog
          sprint={sprint}
          project={project}
          onClose={() => setCompleting(false)}
          onCompleted={() => {
            setCompleting(false);
            onChanged();
          }}
        />
      )}
    </section>
  );
}
