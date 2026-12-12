import { useCallback, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { GOAL_RESULTS, api, canEdit, canManageRetro, type GoalResult, type Retro } from "../api";
import { RetroDataStep } from "../components/RetroData";
import { ActionsStep, CloseStep, PreviousActionsStep } from "../components/RetroActions";
import { DiscussStep, WriteStep, useBoard } from "../components/RetroCards";
import { Viewers } from "../components/Viewers";
import { ScopeSummary, sprintDates } from "../components/SprintHeader";
import { useProjectCtx } from "../project";
import { useLive } from "../useLive";
import { ErrorNote, Field, Tabs, errorMessage, fmtTime, useLoad } from "../ui";
import { RetroStateBadge, goalLabel } from "./RetroList";

const plural = (n: number, one: string) => `${n} ${n === 1 ? one : one + "s"}`;

/** One sprint's retrospective. */
export function RetroPage() {
  const { retroID = "" } = useParams();
  const { project } = useProjectCtx();
  const retro = useLoad(() => api.retro(Number(retroID)), [retroID]);
  const manage = canManageRetro(project);
  const write = canEdit(project);
  const ctl = useBoard(Number(retroID));
  const actions = useLoad(() => api.retroActions(Number(retroID)), [retroID]);
  const navigate = useNavigate();
  // Everything on the page follows the retro's stream: the retro itself, the cards, and the actions.
  const { reload: reloadRetro } = retro;
  const { reload: reloadActions } = actions;
  const { refetch } = ctl;
  const gone = retro.error !== null;
  const { live } = useLive(
    `/api/v1/retros/${retroID}/events`,
    useCallback(async () => {
      reloadRetro();
      reloadActions();
      await refetch();
    }, [reloadRetro, reloadActions, refetch]),
    !gone,
  );
  const [error, setError] = useState<string | null>(null);

  if (retro.error) {
    return (
      <section>
        <p className="crumbs"><Link to={`/p/${project.key}/retros`}>Retros</Link></p>
        <ErrorNote error={retro.error} />
      </section>
    );
  }
  const r = retro.data;
  if (!r) return <section><p className="muted">Loading...</p></section>;
  const sp = r.sprint;

  async function remove() {
    if (!r || !window.confirm(`Delete the retro for ${r.sprint.name}?`)) return;
    try {
      await api.deleteRetro(r.id);
      navigate(`/p/${project.key}/retros`);
    } catch (e) {
      setError(errorMessage(e));
    }
  }

  return (
    <section aria-labelledby="retro-title">
      <p className="crumbs"><Link to={`/p/${project.key}/retros`}>Retros</Link> / {sp.name}</p>
      <div className="sprint-section-head">
        <div>
          <h2 id="retro-title">Retro: {sp.name} <RetroStateBadge state={r.state} /></h2>
          <p className="muted small">
            Facilitator {r.facilitator.name} · started {fmtTime(r.created_at)} · sprint {sp.state === "closed" ? "closed" : "running"}, {sprintDates(sp)}
          </p>
        </div>
        <div className="sprint-buttons row">
          <span className={`live ${live ? "on" : "off"}`} role="status">
            {live ? "Live" : "Reconnecting: refreshing every few seconds"}
          </span>
          {manage && <button className="danger" onClick={() => void remove()}>Delete retro</button>}
        </div>
      </div>
      <Viewers people={ctl.board?.viewers ?? []} />
      <ErrorNote error={error} />

      <div className="card retro-overview" aria-labelledby="overview-heading">
        <h3 id="overview-heading" className="section-title">The sprint</h3>
        {sp.goal ? <p className="prose"><strong>Goal:</strong> {sp.goal}</p> : <p className="muted">This sprint had no goal written.</p>}
        <p>
          {sp.committed_points !== null && <>Committed <strong>{sp.committed_points}</strong> points ({plural(sp.committed_count ?? 0, "ticket")}). </>}
          {sp.state === "closed" && sp.completed_points !== null ? (
            <>Completed <strong>{sp.completed_points}</strong> points ({plural(sp.completed_count ?? 0, "ticket")}).</>
          ) : (
            <>Done so far <strong>{sp.done_points}</strong> of {sp.points} points ({plural(sp.done_count, "ticket")} of {sp.ticket_count}).</>
          )}
        </p>
        <ScopeSummary scope={sp.scope} />
      </div>

      <Tabs
        label="Retro steps"
        tabs={[
          { id: "data", label: "Sprint data", panel: <RetroDataStep retroId={r.id} version={r.state === "closed" ? 2 : 1} /> },
          { id: "previous", label: "Last actions", panel: <PreviousActionsStep retroId={r.id} /> },
          { id: "write", label: "Write", panel: <WriteStep retro={r} ctl={ctl} canWrite={write} manage={manage} onRetroChanged={retro.reload} /> },
          {
            id: "discuss",
            label: "Discuss",
            panel: (
              <DiscussStep
                retro={r} ctl={ctl} canWrite={write} manage={manage} onRetroChanged={retro.reload}
                actionCount={actions.data?.items.length ?? 0} recommended={actions.data?.recommended ?? 3} onActionAdded={actions.reload}
              />
            ),
          },
          { id: "actions", label: "Actions", panel: <ActionsStep retro={r} manage={manage} actions={actions} /> },
          { id: "goal", label: "Sprint goal", panel: <GoalCheck retro={r} manage={manage} onSaved={retro.reload} /> },
          {
            id: "close",
            label: "Close",
            panel: <CloseStep retro={r} manage={manage} count={actions.data?.items.length ?? 0} onClosed={() => { retro.reload(); ctl.reload(); actions.reload(); }} />,
          },
        ]}
      />
    </section>
  );
}

/** Did the sprint meet its goal? Anyone can read the answer; the facilitator records it. */
function GoalCheck({ retro, manage, onSaved }: { retro: Retro; manage: boolean; onSaved: () => void }) {
  const [result, setResult] = useState<GoalResult | null>(retro.goal_result);
  const [note, setNote] = useState(retro.goal_note);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const editable = manage && retro.state !== "closed";

  async function save(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setSaved(false);
    try {
      await api.setRetroGoal(retro.id, result, note);
      setSaved(true);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  if (!editable) {
    return (
      <div className="card" aria-labelledby="goal-heading">
        <h3 id="goal-heading" className="section-title">Sprint goal check</h3>
        <p><strong>{goalLabel(retro.goal_result)}</strong></p>
        {retro.goal_note && <p className="prose">{retro.goal_note}</p>}
      </div>
    );
  }
  return (
    <form className="card stack" onSubmit={save} aria-labelledby="goal-heading">
      <h3 id="goal-heading" className="section-title">Sprint goal check</h3>
      <fieldset className="goal-options">
        <legend className="sr-only">Was the sprint goal met?</legend>
        {GOAL_RESULTS.map((g) => (
          <label key={g.value} className="check">
            <input type="radio" name="goal" checked={result === g.value} onChange={() => setResult(g.value)} />
            {g.label}
          </label>
        ))}
        <button type="button" className="secondary" disabled={result === null} onClick={() => setResult(null)}>Clear</button>
      </fieldset>
      <Field label="Note (what got in the way, or what made it work)">
        <textarea rows={3} value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <ErrorNote error={error} />
      <div className="row">
        <button type="submit">Save goal check</button>
        {saved && <span role="status" className="ok">Saved</span>}
      </div>
    </form>
  );
}
