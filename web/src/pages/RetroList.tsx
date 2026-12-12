import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { GOAL_RESULTS, api, canManageRetro, type Retro } from "../api";
import { RetroTrends } from "../components/RetroTrends";
import { sprintDates } from "../components/SprintHeader";
import { useProjectCtx } from "../project";
import { ErrorNote, Field, ScrollRegion, errorMessage, fmtDate, useLoad } from "../ui";

export const retroPath = (projectKey: string, id: number) => `/p/${projectKey}/retros/${id}`;

const STATE_LABEL: Record<Retro["state"], string> = { collecting: "Collecting", discussing: "Discussing", closed: "Closed" };

export function RetroStateBadge({ state }: { state: Retro["state"] }) {
  const cls = state === "closed" ? "cat-done" : state === "discussing" ? "cat-in_progress" : "cat-todo";
  return <span className={`badge ${cls}`}>{STATE_LABEL[state]}</span>;
}

export const goalLabel = (r: Retro["goal_result"]) => GOAL_RESULTS.find((g) => g.value === r)?.label ?? "Not checked";

/** The retros tab: a project's sprint retrospectives, and a way to start one. */
export function RetroList() {
  const { project, token } = useProjectCtx();
  const [params] = useSearchParams();
  const retros = useLoad(() => api.retros(project.key), [project.key, token]);
  const sprints = useLoad(() => api.sprints(project.key), [project.key, token]);
  const manage = canManageRetro(project);

  const withRetro = new Set((retros.data ?? []).map((r) => r.sprint.id));
  const candidates = (sprints.data ?? []).filter((s) => s.state !== "planned" && !withRetro.has(s.id));

  return (
    <section>
      <h2>Retrospectives</h2>
      <p className="muted">
        Look back on a sprint: the numbers, what to keep doing, stop doing, and start doing, and the actions that follow.
      </p>
      <ErrorNote error={retros.error ?? sprints.error} />
      {manage && (
        <StartRetro
          key={candidates.map((c) => c.id).join(",")}
          candidates={candidates}
          preselect={Number(params.get("sprint")) || undefined}
          projectKey={project.key}
        />
      )}
      {retros.loading && !retros.data && <p className="muted">Loading...</p>}
      {retros.data && retros.data.length === 0 && (
        <p className="empty-list muted">
          No retrospectives yet.{manage ? " Start one for a sprint that has begun." : " A maintainer can start one."}
        </p>
      )}
      {retros.data && retros.data.length > 0 && (
        <ScrollRegion label="Retrospectives">
          <table>
            <thead>
              <tr>
                <th>Sprint</th>
                <th>Dates</th>
                <th>State</th>
                <th>Sprint goal</th>
                <th>Facilitator</th>
                <th>Started</th>
              </tr>
            </thead>
            <tbody>
              {retros.data.map((r) => (
                <tr key={r.id}>
                  <td><Link to={retroPath(project.key, r.id)}>{r.sprint.name}</Link></td>
                  <td>{sprintDates(r.sprint)}</td>
                  <td><RetroStateBadge state={r.state} /></td>
                  <td>{goalLabel(r.goal_result)}</td>
                  <td>{r.facilitator.name}</td>
                  <td>{fmtDate(r.created_at.slice(0, 10))}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      )}
      <RetroTrends projectKey={project.key} token={token} />
    </section>
  );
}

function StartRetro({
  candidates,
  preselect,
  projectKey,
}: {
  candidates: { id: number; name: string; state: string }[];
  preselect?: number;
  projectKey: string;
}) {
  const navigate = useNavigate();
  const [sprintId, setSprintId] = useState<number | "">(candidates.find((c) => c.id === preselect)?.id ?? candidates[0]?.id ?? "");
  const [error, setError] = useState<string | null>(null);
  if (candidates.length === 0) return <p className="muted">Every sprint that has begun already has a retro.</p>;

  async function start() {
    if (sprintId === "") return;
    setError(null);
    try {
      const r = await api.createRetro(sprintId);
      navigate(retroPath(projectKey, r.id));
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  return (
    <div className="card row start-retro">
      <Field label="Start a retro for">
        <select value={sprintId} onChange={(e) => setSprintId(Number(e.target.value))}>
          {candidates.map((c) => (
            <option key={c.id} value={c.id}>{c.name} ({c.state})</option>
          ))}
        </select>
      </Field>
      <button onClick={() => void start()}>Start retro</button>
      <ErrorNote error={error} />
    </div>
  );
}
