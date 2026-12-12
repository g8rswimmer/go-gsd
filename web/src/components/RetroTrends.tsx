import { RETRO_COLUMNS, api, type ActionTally, type RetroTrends as Trends } from "../api";
import { ErrorNote, useLoad } from "../ui";
import { BarChart, DataTable, LineChart } from "./charts";

const pct = (v: number | null) => (v === null ? null : `${Math.round(v * 100)}%`);
const plural = (n: number, one: string) => `${n} ${n === 1 ? one : one + "s"}`;
const columnLabel = (c: string) => RETRO_COLUMNS.find((x) => x.value === c)?.label ?? c;

function tallySentence(t: ActionTally): string {
  if (t.total === 0) return "No actions have been agreed yet.";
  const parts = [`${t.done} done on time`, `${t.done_late} done late`, `${t.open} still open`, `${t.overdue} overdue`];
  return `Of ${plural(t.total, "action")} agreed in all: ${parts.join(", ")}.`;
}

/**
 * What the project's retros show read together: whether the actions got done,
 * how the team's pulse moved, say/do and carry-over, and the topics that keep
 * coming back. Everything is an aggregate; nothing says who wrote or scored what.
 */
export function RetroTrends({ projectKey, token }: { projectKey: string; token: number }) {
  const load = useLoad(() => api.retroTrends(projectKey), [projectKey, token]);
  const t: Trends | null = load.data;
  if (load.error) return <ErrorNote error={load.error} />;
  if (!t || t.retros.length === 0) return null;

  const labels = t.retros.map((r) => r.sprint);
  const withActions = t.retros.filter((r) => r.actions.total > 0).length;
  const withPulse = t.retros.filter((r) => r.pulse !== null).length;
  const closed = t.retros.filter((r) => r.say_do !== null || r.carry_over !== null).length;

  return (
    <div className="card stack retro-trends" aria-labelledby="trends-heading">
      <h3 id="trends-heading" className="section-title">How the retros are going</h3>
      <p className="muted small">
        The most recent {plural(t.retros.length, "retro")}, oldest first. These are team figures: nothing here says who gave which score or wrote which card.
      </p>

      <h4>Did the actions get done?</h4>
      <p>{tallySentence(t.follow_through)}</p>
      {withActions > 0 && (
        <BarChart
          label="Actions of each retro by how they stand today"
          labels={labels}
          yTitle="Actions"
          series={[
            { name: "Done", values: t.retros.map((r) => r.actions.done), tone: 2 },
            { name: "Done late", values: t.retros.map((r) => r.actions.done_late), tone: 3 },
            { name: "Open", values: t.retros.map((r) => r.actions.open), tone: 0 },
            { name: "Overdue", values: t.retros.map((r) => r.actions.overdue), tone: 4 },
          ]}
        />
      )}

      <h4>Team health</h4>
      {withPulse >= 2 ? (
        <LineChart
          label="Average team health pulse of each retro"
          labels={t.retros.filter((r) => r.pulse !== null).map((r) => r.sprint)}
          series={[{ name: "Pulse (1 to 5)", values: t.retros.filter((r) => r.pulse !== null).map((r) => Math.round((r.pulse ?? 0) * 10) / 10), tone: 2 }]}
          yTitle="Average score"
          max={5}
        />
      ) : (
        <p className="muted">The pulse trend appears once two retros have an average. An average needs 3 answers; it is never shown for fewer.</p>
      )}

      <h4>Against the commitment</h4>
      {closed >= 2 ? (
        <LineChart
          label="Say/do ratio and carry-over of each closed retro's sprint"
          labels={t.retros.filter((r) => r.say_do !== null || r.carry_over !== null).map((r) => r.sprint)}
          series={[
            { name: "Say/do (%)", values: t.retros.filter((r) => r.say_do !== null || r.carry_over !== null).map((r) => (r.say_do === null ? null : Math.round(r.say_do * 100))), tone: 2 },
            { name: "Carry-over (%)", values: t.retros.filter((r) => r.say_do !== null || r.carry_over !== null).map((r) => (r.carry_over === null ? null : Math.round(r.carry_over * 100))), tone: 3 },
          ]}
          yTitle="Percent"
        />
      ) : (
        <p className="muted">Say/do and carry-over are taken from the data frozen when a retro closes, so they appear once two retros are closed.</p>
      )}

      <h4>Topics that keep coming back</h4>
      {t.themes.length === 0 ? (
        <p className="muted">None yet. When a card is marked as a repeat of an earlier one (in the Write step), the topic is counted here.</p>
      ) : (
        <ul className="themes">
          {t.themes.map((th) => (
            <li key={th.text + th.sprints.join()}>
              <strong>{th.text}</strong> <span className="badge cat-todo">{columnLabel(th.column)}</span>
              <div className="muted small">Came back in {th.retros} retros: {th.sprints.join(", ")}</div>
            </li>
          ))}
        </ul>
      )}

      <DataTable
        caption="The retros, with their actions, pulse, say/do and carry-over"
        columns={["Retro", "Actions", "Done", "Done late", "Open", "Overdue", "Pulse", "Answers", "Say/do", "Carry-over"]}
        rows={t.retros.map((r) => [
          r.sprint, r.actions.total, r.actions.done, r.actions.done_late, r.actions.open, r.actions.overdue,
          r.pulse === null ? null : (Math.round(r.pulse * 10) / 10).toFixed(1), r.pulse_answers, pct(r.say_do), pct(r.carry_over),
        ])}
      />
    </div>
  );
}
