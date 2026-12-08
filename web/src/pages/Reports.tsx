import { useMemo, useState, type ReactNode } from "react";
import { Link, useOutletContext, useSearchParams } from "react-router-dom";
import {
  TICKET_TYPES,
  api,
  type AgeReport,
  type Cfd,
  type CompletionRow,
  type Deferral,
  type Distribution,
  type EpicProgress,
  type FlowBucket,
  type ReportFilter,
  type SprintReport,
  type ThroughputBucket,
  type TimeInStatus,
  type VelocityRow,
  type WorkloadRow,
} from "../api";
import { BarChart, ControlChart, DataTable, LineChart, StackedArea, shortDate, type ControlPoint } from "../components/charts";
import type { ProjectCtx } from "../project";
import { ErrorNote, Field, ScrollRegion, fmtTime, useLoad } from "../ui";

const TABS = [
  { id: "flow", label: "Flow" },
  { id: "bottlenecks", label: "Bottlenecks" },
  { id: "sprints", label: "Sprints" },
  { id: "work", label: "Work" },
  { id: "delivery", label: "Delivery" },
] as const;
type TabId = (typeof TABS)[number]["id"];

const WEEK_PRESETS = [4, 8, 12, 26];

/** UTC calendar date n days from today: the server reports in UTC days. */
function utcDay(offset = 0): string {
  const d = new Date();
  d.setUTCDate(d.getUTCDate() + offset);
  return d.toISOString().slice(0, 10);
}
const d2 = (n: number) => (Math.round(n * 100) / 100).toString();
const tickets = (n: number) => `${n} ticket${n === 1 ? "" : "s"}`;
const dayWord = (n: number) => `${d2(n)} day${d2(n) === "1" ? "" : "s"}`;

/**
 * The reports: flow, bottlenecks, sprints, work in hand, and delivery against
 * due dates. The filter lives in the URL, so a view can be shared. Inside a
 * project it is fixed to that project; on its own it covers any projects.
 */
export function Reports({ scoped = false }: { scoped?: boolean }) {
  const ctx = useOutletContext<ProjectCtx | null>();
  const fixedKey = scoped ? ctx?.project.key : undefined;
  const [params, setParams] = useSearchParams();
  const tab = (TABS.find((t) => t.id === params.get("tab"))?.id ?? "flow") as TabId;

  const projects = useLoad(() => (scoped ? Promise.resolve([]) : api.projects()), [scoped]);
  const teams = useLoad(() => api.teams(), []);

  const filter: ReportFilter = useMemo(
    () => ({
      from: params.get("from") ?? utcDay(-83),
      to: params.get("to") ?? utcDay(),
      projects: fixedKey ? [fixedKey] : params.getAll("project"),
      team: params.get("team") ?? "",
      types: params.getAll("type"),
    }),
    [params, fixedKey],
  );
  const filterKey = JSON.stringify(filter);

  function update(mut: (p: URLSearchParams) => void) {
    const next = new URLSearchParams(params);
    mut(next);
    setParams(next, { replace: true });
  }
  const set = (k: string, v: string) => update((p) => (v ? p.set(k, v) : p.delete(k)));
  const toggle = (k: string, v: string) =>
    update((p) => {
      const cur = p.getAll(k);
      p.delete(k);
      (cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v]).forEach((x) => p.append(k, x));
    });
  const preset = (weeks: number) =>
    update((p) => {
      p.set("to", utcDay());
      p.set("from", utcDay(-(weeks * 7 - 1)));
    });

  const oneProject = filter.projects.length === 1 ? filter.projects[0] : null;
  const heading = scoped ? "Reports" : "Reports";

  return (
    <section aria-labelledby="reports-heading" className={scoped ? undefined : "reports-page"}>
      {scoped ? <h2 id="reports-heading" className="sr-only">{heading}</h2> : (
        <>
          <p className="crumbs"><Link to="/">Projects</Link> / Reports</p>
          <h1 id="reports-heading">{heading}</h1>
        </>
      )}

      <form className="card report-filters" onSubmit={(e) => e.preventDefault()}>
        <div className="row">
          <Field label="From">
            <input type="date" value={filter.from} max={filter.to} onChange={(e) => set("from", e.target.value)} />
          </Field>
          <Field label="To">
            <input type="date" value={filter.to} min={filter.from} onChange={(e) => set("to", e.target.value)} />
          </Field>
          <div className="presets" role="group" aria-label="Date range">
            {WEEK_PRESETS.map((w) => (
              <button key={w} type="button" className="secondary" onClick={() => preset(w)}>{w} weeks</button>
            ))}
          </div>
        </div>
        <div className="row">
          {!scoped && (
            <fieldset className="checks">
              <legend>Projects <span className="muted">(none ticked: all)</span></legend>
              {(projects.data ?? []).map((p) => (
                <label key={p.key}>
                  <input type="checkbox" checked={filter.projects.includes(p.key)} onChange={() => toggle("project", p.key)} /> {p.key}
                </label>
              ))}
            </fieldset>
          )}
          <Field label="Team">
            <select value={filter.team} onChange={(e) => set("team", e.target.value)}>
              <option value="">Any team</option>
              {(teams.data ?? []).map((t) => (<option key={t.id} value={t.id}>{t.name}</option>))}
            </select>
          </Field>
          <fieldset className="checks">
            <legend>Types <span className="muted">(none ticked: all)</span></legend>
            {TICKET_TYPES.filter((t) => t !== "epic").map((t) => (
              <label key={t}>
                <input type="checkbox" checked={filter.types.includes(t)} onChange={() => toggle("type", t)} /> {t}
              </label>
            ))}
          </fieldset>
        </div>
        <p className="muted small">
          Days are UTC. The team is the one that owns a ticket's component. Epics are never counted: they hold work, they are not work.
        </p>
      </form>

      <nav className="subnav" aria-label="Report">
        {TABS.map((t) => (
          <Link
            key={t.id}
            to={{ search: (() => { const n = new URLSearchParams(params); n.set("tab", t.id); return n.toString(); })() }}
            replace
            className={tab === t.id ? "active" : undefined}
            aria-current={tab === t.id ? "page" : undefined}
          >
            {t.label}
          </Link>
        ))}
      </nav>

      <div key={filterKey + tab}>
        {tab === "flow" && <FlowTab filter={filter} />}
        {tab === "bottlenecks" && <BottlenecksTab filter={filter} />}
        {tab === "sprints" && <SprintsTab filter={filter} project={oneProject} />}
        {tab === "work" && <WorkTab filter={filter} project={oneProject} />}
        {tab === "delivery" && <DeliveryTab filter={filter} />}
      </div>
    </section>
  );
}

// ---- shared bits ----

function Panel({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  return (
    <section className="report" aria-label={title}>
      <h2>{title}</h2>
      {intro && <p className="muted">{intro}</p>}
      {children}
    </section>
  );
}

function Loading<T>({ load, children }: { load: { data: T | null; error: string | null }; children: (d: T) => ReactNode }) {
  if (load.error) return <ErrorNote error={load.error} />;
  if (!load.data) return <p className="muted">Loading...</p>;
  return <>{children(load.data)}</>;
}

function Stats({ items }: { items: { label: string; value: ReactNode; hint?: string }[] }) {
  return (
    <dl className="stats">
      {items.map((s) => (
        <div key={s.label} title={s.hint}>
          <dt>{s.label}</dt>
          <dd>{s.value}</dd>
        </div>
      ))}
    </dl>
  );
}

function Empty({ children }: { children: ReactNode }) {
  return <p className="empty-report">{children}</p>;
}

const weekLabel = (b: { start: string; end: string }) => `${shortDate(b.start)}–${shortDate(b.end)}`;

function Days({ n }: { n: number }) {
  return <>{d2(n)} <span className="muted">{d2(n) === "1" ? "day" : "days"}</span></>;
}

// ---- Flow ----

function FlowTab({ filter }: { filter: ReportFilter }) {
  const key = JSON.stringify(filter);
  const cycle = useLoad(() => api.report<Distribution>("cycle-time", filter), [key]);
  const lead = useLoad(() => api.report<Distribution>("lead-time", filter), [key]);
  const through = useLoad(() => api.report<{ buckets: ThroughputBucket[] }>("throughput", filter), [key]);
  const flow = useLoad(() => api.report<{ buckets: FlowBucket[] }>("created-vs-resolved", filter), [key]);

  return (
    <>
      <Panel
        title="Cycle time"
        intro={
          <>
            How long finished tickets took from first being worked on to done.{" "}
            {cycle.data?.cycle_time_statuses?.length ? (
              <>The clock starts when a ticket first enters {cycle.data.cycle_time_statuses.join(", ")}. </>
            ) : null}
            Each dot is a ticket; the line is a rolling average and the band one standard deviation either side.
          </>
        }
      >
        <Loading load={cycle}>{(d) => <DistributionView d={d} name="Cycle time" showExcluded />}</Loading>
      </Panel>
      <Panel title="Lead time" intro="How long finished tickets took from being created to done: the wait for work to start plus the work itself.">
        <Loading load={lead}>{(d) => <DistributionView d={d} name="Lead time" />}</Loading>
      </Panel>
      <Panel title="Throughput" intro="Tickets finished in each seven-day period, ending on the last date shown.">
        <Loading load={through}>
          {({ buckets }) =>
            buckets.every((b) => b.count === 0) ? <Empty>Nothing was finished in this range.</Empty> : (
              <>
                <BarChart label="Tickets finished per week" labels={buckets.map(weekLabel)} series={[{ name: "Tickets finished", values: buckets.map((b) => b.count), tone: 2 }]} yTitle="Tickets" />
                <DataTable caption="Throughput" columns={["Week", "Tickets", "Points"]} rows={buckets.map((b) => [weekLabel(b), b.count, b.points])} />
              </>
            )
          }
        </Loading>
      </Panel>
      <Panel title="Created vs resolved" intro="Tickets created against tickets finished each week. When the created bars run ahead, the backlog is growing.">
        <Loading load={flow}>
          {({ buckets }) =>
            buckets.every((b) => b.created === 0 && b.resolved === 0) ? <Empty>No tickets were created or finished in this range.</Empty> : (
              <>
                <BarChart
                  label="Tickets created and resolved per week"
                  labels={buckets.map(weekLabel)}
                  series={[{ name: "Created", values: buckets.map((b) => b.created), tone: 0 }, { name: "Resolved", values: buckets.map((b) => b.resolved), tone: 2 }]}
                  yTitle="Tickets"
                />
                <p className="muted">Over the range, {buckets[buckets.length - 1].cumulative >= 0 ? "the backlog grew by" : "the backlog shrank by"} {Math.abs(buckets[buckets.length - 1].cumulative)}.</p>
                <DataTable
                  caption="Created versus resolved"
                  columns={["Week", "Created", "Resolved", "Difference", "Running total"]}
                  rows={buckets.map((b) => [weekLabel(b), b.created, b.resolved, b.diff, b.cumulative])}
                />
              </>
            )
          }
        </Loading>
      </Panel>
    </>
  );
}

function DistributionView({ d, name, showExcluded = false }: { d: Distribution; name: string; showExcluded?: boolean }) {
  if (d.samples.length === 0) {
    return <Empty>No tickets were finished in this range{showExcluded && d.excluded ? `, apart from ${d.excluded} that never entered a cycle-time status` : ""}.</Empty>;
  }
  const s = d.summary;
  const points: ControlPoint[] = d.samples.map((x) => ({
    key: x.key, title: x.title, at: Date.parse(x.resolved_at), atLabel: x.resolved_at.slice(0, 10),
    days: x.days, average: x.average, lower: x.lower, upper: x.upper,
  }));
  return (
    <>
      <Stats
        items={[
          { label: "Tickets", value: s.count },
          { label: "Average", value: <Days n={s.mean} /> },
          { label: "Median", value: <Days n={s.median} /> },
          { label: "85th percentile", value: <Days n={s.p85} />, hint: "85% of tickets finished in this time or less" },
          { label: "Fastest to slowest", value: <>{d2(s.min)} to {d2(s.max)}</> },
          { label: "Std. deviation", value: d2(s.std_dev) },
        ]}
      />
      <ControlChart label={`${name} of each finished ticket, with rolling average`} points={points} />
      <p className="muted small">
        Rolling average over {d.window} tickets.
        {showExcluded && d.excluded > 0 && ` ${d.excluded} finished ticket${d.excluded === 1 ? " was" : "s were"} left out because ${d.excluded === 1 ? "it" : "they"} never entered a cycle-time status.`}
      </p>
      <DataTable
        caption={`${name} per ticket`}
        columns={["Ticket", "Title", "Resolved", "Days", "Rolling average", "Band"]}
        rows={d.samples.map((x) => [x.key, x.title, x.resolved_at.slice(0, 10), d2(x.days), d2(x.average), `${d2(x.lower)} to ${d2(x.upper)}`])}
      />
    </>
  );
}

// ---- Bottlenecks ----

const STATUS_TONES = [0, 1, 3, 4];

function BottlenecksTab({ filter }: { filter: ReportFilter }) {
  const key = JSON.stringify(filter);
  const tis = useLoad(() => api.report<TimeInStatus>("time-in-status", filter), [key]);
  const cfd = useLoad(() => api.report<Cfd>("cfd", filter), [key]);
  return (
    <>
      <Panel
        title="Time in status"
        intro="How long tickets sit in each stage per visit, from the date range, up to now. The in-progress stage where work waits longest is the bottleneck."
      >
        <Loading load={tis}>
          {(d) => {
            if (d.statuses.length === 0) return <Empty>No tickets spent time in any status in this range.</Empty>;
            const max = Math.max(...d.statuses.map((s) => s.avg_days), 0.01);
            const worst = d.statuses.find((s) => s.bottleneck);
            return (
              <>
                <p className={worst ? "callout bottleneck-note" : "callout"} role="status">
                  {worst ? (
                    <>
                      <strong>Bottleneck: {worst.status}.</strong> Work waits {d2(worst.avg_days)} days per visit there, across {worst.visits} visits.
                    </>
                  ) : (
                    <>No bottleneck stands out: no in-progress stage has been entered {d.min_visits} or more times.</>
                  )}
                </p>
                <ul className="hbars" aria-label="Average days per visit by status">
                  {d.statuses.map((s) => (
                    <li key={s.status} className={s.bottleneck ? "bottleneck" : undefined}>
                      <span className="hb-name">{s.status}{s.bottleneck && <span className="label warn">Bottleneck</span>}</span>
                      <span className="hb-track" aria-hidden="true">
                        <span className={`hb-bar cat-${s.category}`} style={{ width: `${(s.avg_days / max) * 100}%` }} />
                      </span>
                      <span className="hb-value">{dayWord(s.avg_days)}</span>
                    </li>
                  ))}
                </ul>
                <DataTable
                  caption="Time in status"
                  columns={["Status", "Visits", "Total days", "Average days per visit"]}
                  rows={d.statuses.map((s) => [s.status, s.visits, d2(s.total_days), d2(s.avg_days)])}
                />
              </>
            );
          }}
        </Loading>
      </Panel>
      <Panel title="Cumulative flow" intro="Tickets in each status at the end of each day. A band that keeps widening is where work piles up; parallel bands mean steady flow.">
        <Loading load={cfd}>
          {(d) => {
            const nonEmpty = d.series.filter((s) => s.counts.some((c) => c > 0));
            if (nonEmpty.length === 0) return <Empty>No tickets existed in this range.</Empty>;
            // Done at the bottom, then the stages in reverse, so the work in flight sits above what is finished.
            const ordered = [...nonEmpty].reverse();
            let inProgress = 0;
            const tones = ordered.map((s) => (s.category === "done" ? 2 : s.category === "todo" ? 5 : STATUS_TONES[inProgress++ % STATUS_TONES.length]));
            return (
              <>
                <StackedArea
                  label="Tickets per status over time"
                  labels={d.dates.map(shortDate)}
                  series={ordered.map((s, i) => ({ name: s.status, counts: s.counts, tone: tones[i] }))}
                  yTitle="Tickets"
                />
                <DataTable
                  caption="Cumulative flow"
                  columns={["Date", ...nonEmpty.map((s) => s.status)]}
                  rows={d.dates.map((date, i) => [date, ...nonEmpty.map((s) => s.counts[i])])}
                />
              </>
            );
          }}
        </Loading>
      </Panel>
    </>
  );
}

// ---- Sprints ----

function SprintsTab({ filter, project }: { filter: ReportFilter; project: string | null }) {
  if (!project) {
    return <Empty>Sprint reports are per project. Choose exactly one project above.</Empty>;
  }
  return <SprintsForProject filter={filter} project={project} />;
}

function SprintsForProject({ filter, project }: { filter: ReportFilter; project: string }) {
  const [params, setParams] = useSearchParams();
  const vel = useLoad(
    // Velocity shows the latest closed sprints however old, unless a range was chosen.
    () => api.report<{ sprints: VelocityRow[]; average: number; window: number }>("velocity", params.has("from") || params.has("to") ? filter : { ...filter, from: "", to: "" }),
    [JSON.stringify(filter), params.has("from"), params.has("to")],
  );
  const sprints = useLoad(() => api.sprints(project), [project]);
  const started = (sprints.data ?? []).filter((s) => s.state !== "planned");
  const chosen =
    started.find((s) => String(s.id) === params.get("sprint")) ??
    started.find((s) => s.state === "active") ??
    [...started].sort((a, b) => (b.completed_at ?? "").localeCompare(a.completed_at ?? ""))[0];

  return (
    <>
      <Panel title="Velocity" intro="Points finished in each completed sprint, against what was committed at the start, with the average of the last three.">
        <Loading load={vel}>
          {(d) =>
            d.sprints.length === 0 ? <Empty>No sprint was completed in this range.</Empty> : (
              <>
                <p className="callout" role="status">Average velocity over the last {Math.min(d.window, d.sprints.length)} sprint{d.sprints.length === 1 ? "" : "s"}: <strong>{d2(d.average)} points</strong>.</p>
                <BarChart
                  label="Committed and completed points per sprint"
                  labels={d.sprints.map((s) => s.name)}
                  series={[{ name: "Committed", values: d.sprints.map((s) => s.committed_points), tone: 5 }, { name: "Completed", values: d.sprints.map((s) => s.completed_points), tone: 2 }]}
                  yTitle="Points"
                />
                <DataTable
                  caption="Velocity"
                  columns={["Sprint", "Committed points", "Completed points", "Committed tickets", "Completed tickets", "Trailing average"]}
                  rows={d.sprints.map((s) => [s.name, s.committed_points, s.completed_points, s.committed_count, s.completed_count, d2(s.trailing_average)])}
                />
              </>
            )
          }
        </Loading>
      </Panel>
      {sprints.error && <ErrorNote error={sprints.error} />}
      {chosen ? (
        <>
          <div className="row">
            <Field label="Sprint">
              <select
                value={chosen.id}
                onChange={(e) => { const n = new URLSearchParams(params); n.set("sprint", e.target.value); setParams(n, { replace: true }); }}
              >
                {started.map((s) => (<option key={s.id} value={s.id}>{s.name}{s.state === "active" ? " (active)" : ""}</option>))}
              </select>
            </Field>
          </div>
          <SprintDetail sprintId={chosen.id} />
        </>
      ) : (
        sprints.data && <Empty>No sprint has been started in this project.</Empty>
      )}
    </>
  );
}

function SprintDetail({ sprintId }: { sprintId: number }) {
  const progress = useLoad(() => api.sprintProgress(sprintId), [sprintId]);
  const report = useLoad(() => api.sprintReport(sprintId), [sprintId]);
  return (
    <>
      <Panel title="Burndown" intro="Points still to finish at the end of each day, against the straight line from the commitment to zero at the end date. Added work lifts the line; finished work drops it.">
        <Loading load={progress}>
          {(d) => {
            const labels = d.days.map((x) => shortDate(x.date));
            return (
              <>
                <LineChart
                  label="Remaining points per day"
                  labels={labels}
                  series={[
                    { name: "Remaining", values: d.days.map((x) => x.remaining), tone: 0 },
                    ...(d.days.some((x) => x.ideal !== null) ? [{ name: "Ideal", values: d.days.map((x) => x.ideal), tone: 5, dashed: true }] : []),
                  ]}
                  yTitle="Points"
                />
                <DataTable
                  caption="Burndown"
                  columns={["Date", "In sprint", "Completed", "Remaining", "Ideal"]}
                  rows={d.days.map((x) => [x.date, x.scope, x.completed, x.remaining, x.ideal === null ? null : d2(x.ideal)])}
                />
              </>
            );
          }}
        </Loading>
      </Panel>
      <Panel title="Burnup" intro="Points in the sprint against points finished. The gap between the lines is what is left; when the top line climbs, the scope grew.">
        <Loading load={progress}>
          {(d) => (
            <LineChart
              label="Scope and completed points per day"
              labels={d.days.map((x) => shortDate(x.date))}
              series={[{ name: "Scope", values: d.days.map((x) => x.scope), tone: 5 }, { name: "Completed", values: d.days.map((x) => x.completed), tone: 2 }]}
              yTitle="Points"
            />
          )}
        </Loading>
      </Panel>
      <Panel title="Sprint report">
        <Loading load={report}>{(r) => <SprintReportView r={r} />}</Loading>
      </Panel>
    </>
  );
}

function SprintReportView({ r }: { r: SprintReport }) {
  const sp = r.sprint;
  const groups: { title: string; tickets: SprintReport["completed"]; points: number; note: string }[] = [
    { title: "Completed", tickets: r.completed, points: r.completed_points, note: "Finished in the sprint." },
    { title: sp.state === "closed" ? "Pushed back" : "Not finished yet", tickets: r.pushed_back, points: r.pushed_back_points, note: sp.state === "closed" ? "Not finished; moved on." : "Still open." },
    { title: "Added after the start", tickets: r.added, points: r.added_points, note: "Joined the sprint once it was running." },
    { title: "Removed", tickets: r.removed, points: r.removed_points, note: "Left the sprint once it was running." },
  ];
  return (
    <>
      <Stats
        items={[
          { label: "Committed at the start", value: <>{sp.committed_points ?? 0} <span className="muted">points · {tickets(sp.committed_count ?? 0)}</span></> },
          { label: "Completed", value: <>{r.completed_points} <span className="muted">points · {tickets(r.completed.length)}</span></> },
          { label: sp.state === "closed" ? "Pushed back" : "Not finished", value: <>{r.pushed_back_points} <span className="muted">points · {tickets(r.pushed_back.length)}</span></> },
          { label: "Added", value: <>{r.added_points} <span className="muted">points · {tickets(r.added.length)}</span></> },
          { label: "Removed", value: <>{r.removed_points} <span className="muted">points · {tickets(r.removed.length)}</span></> },
        ]}
      />
      {sp.scope.changed_count > 0 && (
        <p className="callout" role="status">
          {sp.scope.changed_count} ticket{sp.scope.changed_count === 1 ? " was" : "s were"} re-estimated, {sp.scope.changed_delta >= 0 ? "adding" : "removing"} {Math.abs(sp.scope.changed_delta)} point{Math.abs(sp.scope.changed_delta) === 1 ? "" : "s"}.
        </p>
      )}
      {groups.map((g) => (
        <details key={g.title} className="sr-group" open={g.tickets.length > 0 && g.title !== "Completed"}>
          <summary>
            <strong>{g.title}</strong> <span className="muted">{g.tickets.length} ticket{g.tickets.length === 1 ? "" : "s"} · {g.points} points · {g.note}</span>
          </summary>
          {g.tickets.length === 0 ? <p className="muted">None.</p> : (
            <ScrollRegion label="Report table">
              <table>
                <thead><tr><th scope="col">Ticket</th><th scope="col">Title</th><th scope="col">Status</th><th scope="col">Points</th></tr></thead>
                <tbody>
                  {g.tickets.map((t) => (
                    <tr key={t.key}>
                      <th scope="row"><Link to={`/t/${t.key}`}>{t.key}</Link></th>
                      <td>{t.title}</td>
                      <td>{t.status}</td>
                      <td>{t.points ?? "–"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </ScrollRegion>
          )}
        </details>
      ))}
    </>
  );
}

// ---- Work in hand ----

function WorkTab({ filter, project }: { filter: ReportFilter; project: string | null }) {
  const key = JSON.stringify(filter);
  const age = useLoad(() => api.report<AgeReport>("age", filter), [key]);
  const load = useLoad(() => api.report<{ rows: WorkloadRow[] }>("workload", filter), [key]);
  return (
    <>
      <Panel title="Average age" intro="How long unfinished tickets have existed, as of now. The date range does not apply.">
        <Loading load={age}>
          {(a) =>
            a.count === 0 ? <Empty>There is no unfinished work.</Empty> : (
              <>
                <Stats items={[{ label: "Unfinished tickets", value: a.count }, { label: "Average age", value: <Days n={a.mean_days} /> }, { label: "Median age", value: <Days n={a.median_days} /> }]} />
                <ScrollRegion label="Report table">
                  <table>
                    <caption className="sr-only">Age by status</caption>
                    <thead><tr><th scope="col">Status</th><th scope="col">Tickets</th><th scope="col">Average age (days)</th><th scope="col">Oldest (days)</th></tr></thead>
                    <tbody>{a.by_status.map((s) => (<tr key={s.status}><th scope="row">{s.status}</th><td>{s.count}</td><td>{d2(s.avg_days)}</td><td>{d2(s.max_days)}</td></tr>))}</tbody>
                  </table>
                </ScrollRegion>
                <h3>Oldest unfinished</h3>
                <ol className="oldest">
                  {a.oldest.map((t) => (
                    <li key={t.key}><Link to={`/t/${t.key}`}>{t.key}</Link> {t.title} <span className="muted">· {t.status} · {d2(t.days)} days</span></li>
                  ))}
                </ol>
              </>
            )
          }
        </Loading>
      </Panel>
      <Panel title="Workload" intro="Open work per person, as of now. The date range does not apply.">
        <Loading load={load}>
          {({ rows }) =>
            rows.length === 0 ? <Empty>There is no unfinished work.</Empty> : (
              <ScrollRegion label="Report table">
                <table>
                  <caption className="sr-only">Open work per assignee</caption>
                  <thead><tr><th scope="col">Person</th><th scope="col">Open tickets</th><th scope="col">In progress</th><th scope="col">Open points</th><th scope="col">Unestimated</th></tr></thead>
                  <tbody>{rows.map((r) => (<tr key={r.name}><th scope="row">{r.name}</th><td>{r.open}</td><td>{r.in_progress}</td><td>{r.open_points}</td><td>{r.unestimated}</td></tr>))}</tbody>
                </table>
              </ScrollRegion>
            )
          }
        </Loading>
      </Panel>
      <Panel title="Epics" intro="Each epic's progress, remaining work, and what has not been estimated.">
        {project ? <EpicsFor project={project} /> : <Empty>Epic reports are per project. Choose exactly one project above.</Empty>}
      </Panel>
    </>
  );
}

function EpicsFor({ project }: { project: string }) {
  const epics = useLoad(() => api.epics(project), [project]);
  return (
    <Loading load={epics}>
      {(list) =>
        list.length === 0 ? <Empty>This project has no epics.</Empty> : (
          <ul className="epic-reports">{list.map((e) => (<EpicRow key={e.key} epic={e} />))}</ul>
        )
      }
    </Loading>
  );
}

function EpicRow({ epic }: { epic: EpicProgress }) {
  const pct = epic.total_points > 0 ? Math.round((epic.done_points / epic.total_points) * 100) : epic.total_count > 0 ? Math.round((epic.done_count / epic.total_count) * 100) : 0;
  const [open, setOpen] = useState(false);
  return (
    <li>
      <details onToggle={(e) => setOpen(e.currentTarget.open)}>
        <summary>
          <Link to={`/t/${epic.key}`} onClick={(e) => e.stopPropagation()}>{epic.key}</Link> <strong>{epic.title}</strong>
          <span className="epic-bar" aria-hidden="true"><span style={{ width: `${pct}%` }} /></span>
          <span className="muted">{epic.done_count}/{epic.total_count} done · {epic.remaining_points} points left{epic.unestimated_count > 0 ? ` · ${epic.unestimated_count} unestimated` : ""}</span>
        </summary>
        {open && <EpicDetail epicKey={epic.key} />}
      </details>
    </li>
  );
}

function EpicDetail({ epicKey }: { epicKey: string }) {
  const rep = useLoad(() => api.epicReport(epicKey), [epicKey]);
  return (
    <Loading load={rep}>
      {(r) => (
        <>
          <Stats
            items={[
              { label: "Done", value: <>{r.done_count} of {r.total_count} <span className="muted">tickets</span></> },
              { label: "Points done", value: <>{r.done_points} of {r.total_points}</> },
              { label: "Points remaining", value: r.remaining_points },
              { label: "Unestimated", value: r.unestimated_count, hint: "Open tickets with no story points" },
            ]}
          />
          <ScrollRegion label="Report table">
            <table>
              <caption className="sr-only">Tickets in {epicKey}</caption>
              <thead><tr><th scope="col">Ticket</th><th scope="col">Title</th><th scope="col">Status</th><th scope="col">Points</th><th scope="col">Sprint</th></tr></thead>
              <tbody>
                {r.children.map((c) => (
                  <tr key={c.key}>
                    <th scope="row"><Link to={`/t/${c.key}`}>{c.key}</Link></th>
                    <td>{c.title}</td>
                    <td>{c.status.name}</td>
                    <td>{c.points ?? "–"}</td>
                    <td>{c.sprint || "–"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollRegion>
        </>
      )}
    </Loading>
  );
}

// ---- Delivery ----

function DeliveryTab({ filter }: { filter: ReportFilter }) {
  const [params, setParams] = useSearchParams();
  const groupBy = params.get("group_by") === "project" ? "project" : "team";
  const key = JSON.stringify(filter);
  const rate = useLoad(() => api.report<{ rows: CompletionRow[] }>("completion-rate", filter, { group_by: groupBy }), [key, groupBy]);
  const defs = useLoad(() => api.report<{ total: number; items: Deferral[] }>("deferrals", filter), [key]);
  return (
    <>
      <Panel
        title="Completion rate"
        intro="Of the tickets whose due date fell in the range, how many were finished on time. Tickets still open but not yet due are not counted against the rate."
      >
        <div className="row">
          <Field label="Group by">
            <select value={groupBy} onChange={(e) => { const n = new URLSearchParams(params); n.set("group_by", e.target.value); setParams(n, { replace: true }); }}>
              <option value="team">Team</option>
              <option value="project">Project</option>
            </select>
          </Field>
        </div>
        <Loading load={rate}>
          {({ rows }) =>
            rows.length === 0 ? <Empty>No ticket had a due date in this range.</Empty> : (
              <>
                <ul className="hbars" aria-label="Completion rate">
                  {rows.map((r) => (
                    <li key={r.group}>
                      <span className="hb-name">{r.group}</span>
                      <span className="hb-track" aria-hidden="true"><span className="hb-bar cat-done" style={{ width: `${(r.rate ?? 0) * 100}%` }} /></span>
                      <span className="hb-value">{r.rate === null ? "nothing due yet" : `${Math.round(r.rate * 100)}%`}</span>
                    </li>
                  ))}
                </ul>
                <ScrollRegion label="Report table">
                  <table>
                    <caption className="sr-only">Completion against due dates</caption>
                    <thead>
                      <tr>
                        <th scope="col">{groupBy === "team" ? "Team" : "Project"}</th><th scope="col">Due</th><th scope="col">On time</th><th scope="col">Late</th>
                        <th scope="col">Overdue</th><th scope="col">Not yet due</th><th scope="col">Rate</th><th scope="col">Deferrals</th>
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((r) => (
                        <tr key={r.group}>
                          <th scope="row">{r.group}</th><td>{r.due}</td><td>{r.on_time}</td><td>{r.late}</td><td>{r.overdue}</td><td>{r.upcoming}</td>
                          <td>{r.rate === null ? "–" : `${Math.round(r.rate * 100)}%`}</td><td>{r.deferrals}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </ScrollRegion>
              </>
            )
          }
        </Loading>
      </Panel>
      <Panel title="Deferrals" intro="Planned work that slipped: a due date moved later, or unfinished work leaving a running sprint (including carry-over when a sprint is completed).">
        <Loading load={defs}>
          {(d) =>
            d.total === 0 ? <Empty>Nothing slipped in this range.</Empty> : (
              <>
                <p className="callout" role="status"><strong>{d.total}</strong> deferral{d.total === 1 ? "" : "s"} in this range{d.total > d.items.length ? ` (showing the latest ${d.items.length})` : ""}.</p>
                <ScrollRegion label="Report table">
                  <table>
                    <caption className="sr-only">Deferrals</caption>
                    <thead><tr><th scope="col">Ticket</th><th scope="col">What slipped</th><th scope="col">From</th><th scope="col">To</th><th scope="col">When</th><th scope="col">By</th></tr></thead>
                    <tbody>
                      {d.items.map((x, i) => (
                        <tr key={`${x.key}${x.at}${i}`}>
                          <th scope="row"><Link to={`/t/${x.key}`}>{x.key}</Link> <span className="muted">{x.title}</span></th>
                          <td>{x.field === "due_date" ? "Due date" : "Sprint"}</td>
                          <td>{x.from || "–"}</td>
                          <td>{x.to || (x.field === "sprint" ? "Backlog" : "–")}</td>
                          <td>{fmtTime(x.at)}</td>
                          <td>{x.actor}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </ScrollRegion>
              </>
            )
          }
        </Loading>
      </Panel>
    </>
  );
}
