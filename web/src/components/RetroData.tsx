import type { ReactNode } from "react";
import { api, type Ratio, type RetroData, type RetroTicket } from "../api";
import { TicketLink } from "../ticketLink";
import { ErrorNote, ScrollRegion, fmtTime, useLoad } from "../ui";
import { BarChart, DataTable, LineChart, StackedArea, shortDate } from "./charts";

const d2 = (n: number) => (Math.round(n * 100) / 100).toString();
const pct = (v: number | null | undefined) => (v === null || v === undefined ? "n/a" : `${Math.round(v * 100)}%`);
const plural = (n: number, one: string) => `${n} ${n === 1 ? one : one + "s"}`;
const points = (n: number) => `${n} point${n === 1 ? "" : "s"}`;
const STATUS_TONES = [0, 1, 3, 4];

/** The definitions the numbers rest on, shown beside them and again at the foot of the step. */
const DEFINITIONS: [string, string][] = [
  ["Committed", "The tickets in the sprint when it started, at their points then."],
  ["Added", "Tickets that joined after the start and are still in the sprint."],
  ["Removed", "Tickets that left after the start. They count as neither completed nor carried over."],
  ["Say/do ratio", "Points of committed tickets that were completed, at their points at the start, over the committed points. 1.0 means every commitment was delivered. Work added mid-sprint does not count towards it."],
  ["Carry-over rate", "Points not completed (and not removed) over committed plus added points. 0% can mean the team under-committed, and the rate does not say why work slipped."],
  ["Scope added", "Added points over committed points."],
  ["Time in lane", "For the sprint's own tickets, the time spent in each status between the sprint's start and its end (or now). The bottleneck is the in-progress status where work waits longest per visit, with at least three visits."],
  ["Cycle time", "From a ticket first entering a status that starts the cycle clock until it was resolved, for tickets resolved during the sprint."],
  ["Unestimated", "Tickets with no points count as zero in every ratio. They are listed so the gap is visible."],
];

function Panel({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  return (
    <section className="report" aria-label={title}>
      <h3 className="section-title">{title}</h3>
      {intro && <p className="muted">{intro}</p>}
      {children}
    </section>
  );
}

function Stat({ label, value, note, hint }: { label: string; value: ReactNode; note?: ReactNode; hint: string }) {
  return (
    <div title={hint}>
      <dt>{label}</dt>
      <dd>{value}{note && <span className="muted small"> {note}</span>}</dd>
    </div>
  );
}

function ratioNote(r: Ratio) {
  return r.count === null ? undefined : `${pct(r.count)} by tickets`;
}

/** The sprint data step: the sprint's tickets and the numbers worked out from them. */
export function RetroDataStep({ retroId, version }: { retroId: number; version: number }) {
  const load = useLoad(() => api.retroData(retroId), [retroId, version]);
  if (load.error) return <ErrorNote error={load.error} />;
  const d = load.data;
  if (!d) return <p className="muted">Loading...</p>;
  return <DataView d={d} />;
}

function DataView({ d }: { d: RetroData }) {
  const f = d.figures;
  const closed = d.sprint.state === "closed";
  return (
    <div className="retro-data">
      <p className="muted small">
        {d.frozen
          ? `The numbers as the team saw them when the retro closed (${fmtTime(d.generated_at)}).`
          : closed
            ? `Worked out from the closed sprint, as of ${fmtTime(d.generated_at)}.`
            : `The sprint is still running; these numbers are live as of ${fmtTime(d.generated_at)}.`}
      </p>

      <dl className="stats" aria-label="Headline numbers">
        <Stat
          label="Say/do ratio"
          value={d.say_do.points === null ? "n/a" : d2(d.say_do.points)}
          note={ratioNote(d.say_do)}
          hint="Points of committed tickets that were completed, over the committed points."
        />
        <Stat
          label="Committed"
          value={points(f.committed.points)}
          note={`(${plural(f.committed.count, "ticket")})`}
          hint="In the sprint when it started."
        />
        <Stat
          label={closed ? "Completed" : "Done so far"}
          value={points(f.completed.points)}
          note={`(${plural(f.completed.count, "ticket")})`}
          hint="Tickets finished, whenever they joined the sprint."
        />
        <Stat
          label="Carry-over rate"
          value={pct(d.carry_over.points)}
          note={`${points(f.not_completed.points)} not done`}
          hint="Points not completed over committed plus added points. 0% can mean under-commitment."
        />
        <Stat
          label="Scope added"
          value={pct(d.scope_added.points)}
          note={`${points(f.added.points)} added, ${points(f.removed.points)} removed`}
          hint="Added points over committed points."
        />
        <Stat
          label="Velocity"
          value={points(d.velocity.completed)}
          note={d.velocity.sprints > 0 ? `vs ${d2(d.velocity.trailing_average)} average of the last ${plural(d.velocity.sprints, "sprint")}` : "no earlier sprints to compare"}
          hint="Completed points against the average of up to three closed sprints before this one."
        />
      </dl>
      {d.unestimated.length > 0 && (
        <p className="muted small">
          {plural(d.unestimated.length, "ticket")} had no estimate and count as zero points: {d.unestimated.map((k, i) => (
            <span key={k}>{i > 0 && ", "}<TicketLink ticketKey={k}>{k}</TicketLink></span>
          ))}.
        </p>
      )}

      <Tickets d={d} />
      <Progress d={d} />
      <Lanes d={d} />
      <Cycle d={d} />
      <Flow d={d} />
      <People d={d} />
      <Trend d={d} />

      <details className="data-table">
        <summary>How these numbers are worked out</summary>
        <dl className="definitions">
          {DEFINITIONS.map(([term, text]) => (
            <div key={term}><dt>{term}</dt><dd>{text}</dd></div>
          ))}
        </dl>
      </details>
    </div>
  );
}

function TicketTable({ caption, rows, extra }: { caption: string; rows: RetroTicket[]; extra?: "unfinished" | "added" | "removed" }) {
  return (
    <ScrollRegion label={caption}>
      <table>
        <caption className="sr-only">{caption}</caption>
        <thead>
          <tr>
            <th scope="col">Ticket</th>
            <th scope="col">Type</th>
            <th scope="col">Points</th>
            <th scope="col">Assignee</th>
            <th scope="col">Status</th>
            {extra === "unfinished" && (
              <>
                <th scope="col">Days in status</th>
                <th scope="col">Times carried</th>
                <th scope="col">Went to</th>
              </>
            )}
            {extra === "added" && <th scope="col">Added</th>}
            {extra === "removed" && <th scope="col">Removed</th>}
          </tr>
        </thead>
        <tbody>
          {rows.map((t) => (
            <tr key={t.key}>
              <th scope="row"><TicketLink ticketKey={t.key}>{t.key}</TicketLink> <span className="muted">{t.title}</span></th>
              <td>{t.type}</td>
              <td>{t.points ?? <span className="muted">none</span>}</td>
              <td>{t.assignee || <span className="muted">Unassigned</span>}</td>
              <td>{t.status}</td>
              {extra === "unfinished" && (
                <>
                  <td>{t.days_in_status === null ? "" : d2(t.days_in_status)}</td>
                  <td>{t.carried > 1 ? <strong>{t.carried}</strong> : t.carried}</td>
                  <td>{t.destination || (t.carried > 0 ? "" : <span className="muted">still here</span>)}</td>
                </>
              )}
              {extra === "added" && <td>{t.added_at ? shortDate(t.added_at.slice(0, 10)) : ""}</td>}
              {extra === "removed" && <td>{t.removed_at ? shortDate(t.removed_at.slice(0, 10)) : ""}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </ScrollRegion>
  );
}

function Tickets({ d }: { d: RetroData }) {
  const done = d.tickets.filter((t) => t.completed);
  const open = d.tickets.filter((t) => !t.completed && t.group !== "removed");
  const added = d.tickets.filter((t) => t.group === "added");
  const removed = d.tickets.filter((t) => t.group === "removed");
  return (
    <>
      <Panel title={`Completed (${done.length})`}>
        {done.length === 0 ? <p className="empty-report">Nothing was completed.</p> : <TicketTable caption="Completed tickets" rows={done} />}
      </Panel>
      <Panel
        title={`Not completed (${open.length})`}
        intro="A ticket carried more than once keeps coming back; ask why before it is carried again."
      >
        {open.length === 0 ? <p className="empty-report">Everything in the sprint was finished.</p> : <TicketTable caption="Tickets not completed" rows={open} extra="unfinished" />}
      </Panel>
      <Panel title={`New work that came in (${added.length})`} intro={`Added after the sprint started: ${points(d.scope.added.points)}, ${pct(d.scope.added_percent)} of the commitment.`}>
        {added.length === 0 ? <p className="empty-report">Nothing was added after the start.</p> : <TicketTable caption="Tickets added during the sprint" rows={added} extra="added" />}
      </Panel>
      <Panel
        title={`Removed (${removed.length})`}
        intro={d.scope.net_reestimate !== 0 ? `Tickets that stayed were re-estimated by ${d.scope.net_reestimate > 0 ? "+" : ""}${d.scope.net_reestimate} points in total.` : undefined}
      >
        {removed.length === 0 ? <p className="empty-report">Nothing was removed.</p> : <TicketTable caption="Tickets removed during the sprint" rows={removed} extra="removed" />}
      </Panel>
      {d.scope.timeline.length > 0 && (
        <DataTable
          caption="When the scope changed"
          columns={["Day", "Added", "Added points", "Removed", "Removed points"]}
          rows={d.scope.timeline.map((x) => [x.date, x.added, x.added_points, x.removed, x.removed_points])}
        />
      )}
    </>
  );
}

function Progress({ d }: { d: RetroData }) {
  const days = d.progress.days;
  return (
    <Panel title="Burndown" intro="Points remaining at the end of each day against the ideal line from the commitment to zero. A rise means scope was added.">
      {days.length === 0 ? <p className="empty-report">No days to chart yet.</p> : (
        <>
          <LineChart
            label="Remaining points per day"
            labels={days.map((x) => shortDate(x.date))}
            series={[
              { name: "Remaining", values: days.map((x) => x.remaining), tone: 0 },
              { name: "Scope", values: days.map((x) => x.scope), tone: 3 },
              ...(days.some((x) => x.ideal !== null) ? [{ name: "Ideal", values: days.map((x) => x.ideal), tone: 5, dashed: true }] : []),
            ]}
            yTitle="Points"
          />
          <DataTable
            caption="Burndown"
            columns={["Date", "In sprint", "Completed", "Remaining", "Ideal"]}
            rows={days.map((x) => [x.date, x.scope, x.completed, x.remaining, x.ideal === null ? null : d2(x.ideal)])}
          />
        </>
      )}
    </Panel>
  );
}

function Lanes({ d }: { d: RetroData }) {
  return (
    <Panel
      title="Time in each lane"
      intro="Where the sprint's own tickets spent their time, during the sprint. The bottleneck is the in-progress lane where work waited longest per visit."
    >
      {d.lanes.length === 0 ? <p className="empty-report">No time recorded yet.</p> : (
        <>
          <BarChart
            label="Days spent in each status"
            labels={d.lanes.map((l) => l.status)}
            series={[{ name: "Total days", values: d.lanes.map((l) => l.total_days), tone: 1 }]}
            yTitle="Days"
          />
          <ScrollRegion label="Time in each lane">
            <table>
              <caption className="sr-only">Time in each lane</caption>
              <thead>
                <tr>
                  <th scope="col">Lane</th><th scope="col">Total days</th><th scope="col">Share</th><th scope="col">Visits</th><th scope="col">Average per visit</th><th scope="col">Note</th>
                </tr>
              </thead>
              <tbody>
                {d.lanes.map((l) => (
                  <tr key={l.status}>
                    <th scope="row">{l.status}</th>
                    <td>{d2(l.total_days)}</td>
                    <td>{pct(l.share)}</td>
                    <td>{l.visits}</td>
                    <td>{d2(l.avg_days)}</td>
                    <td>{l.bottleneck ? <strong>Bottleneck</strong> : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollRegion>
        </>
      )}
    </Panel>
  );
}

function Cycle({ d }: { d: RetroData }) {
  const c = d.cycle;
  return (
    <Panel title="Cycle time" intro="From starting work to resolved, for tickets finished during the sprint.">
      {c.summary.count === 0 ? <p className="empty-report">No ticket with a cycle time finished in this sprint.</p> : (
        <>
          <dl className="stats" aria-label="Cycle time">
            <Stat label="Tickets" value={c.summary.count} hint="Tickets resolved during the sprint that entered a cycle-time status." />
            <Stat label="Average" value={`${d2(c.summary.mean)} days`} hint="Mean cycle time." />
            <Stat label="Median" value={`${d2(c.summary.median)} days`} hint="Half finished faster than this." />
            <Stat label="85th percentile" value={`${d2(c.summary.p85)} days`} hint="85% finished within this time." />
          </dl>
          <ScrollRegion label="The slowest tickets">
            <table>
              <caption className="sr-only">The slowest tickets to finish</caption>
              <thead><tr><th scope="col">Slowest</th><th scope="col">Type</th><th scope="col">Days</th></tr></thead>
              <tbody>
                {c.slowest.map((s) => (
                  <tr key={s.key}>
                    <th scope="row"><TicketLink ticketKey={s.key}>{s.key}</TicketLink> <span className="muted">{s.title}</span></th>
                    <td>{s.type}</td>
                    <td>{d2(s.days)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollRegion>
        </>
      )}
      {c.excluded > 0 && <p className="muted small">{plural(c.excluded, "finished ticket")} never entered a cycle-time status and are left out.</p>}
    </Panel>
  );
}

function Flow({ d }: { d: RetroData }) {
  const nonEmpty = d.flow.series.filter((s) => s.counts.some((c) => c > 0));
  if (nonEmpty.length === 0) return null;
  const ordered = [...nonEmpty].reverse();
  let inProgress = 0;
  const tones = ordered.map((s) => (s.category === "done" ? 2 : s.category === "todo" ? 5 : STATUS_TONES[inProgress++ % STATUS_TONES.length]));
  return (
    <Panel title="Cumulative flow" intro="The sprint's tickets in each status at the end of each day. A widening band is a pile-up.">
      <StackedArea
        label="Tickets per status over the sprint"
        labels={d.flow.dates.map(shortDate)}
        series={ordered.map((s, i) => ({ name: s.status, counts: s.counts, tone: tones[i] }))}
        yTitle="Tickets"
      />
      <DataTable
        caption="Cumulative flow"
        columns={["Date", ...nonEmpty.map((s) => s.status)]}
        rows={d.flow.dates.map((date, i) => [date, ...nonEmpty.map((s) => s.counts[i])])}
      />
    </Panel>
  );
}

function People({ d }: { d: RetroData }) {
  return (
    <>
      <Panel title="Workload by person" intro="Points finished and still open per assignee. A lopsided spread is worth a conversation.">
        <DataTable
          caption="Workload by person"
          columns={["Person", "Done tickets", "Done points", "Open tickets", "Open points", "Unestimated"]}
          rows={d.workload.map((p) => [p.name, p.done_count, p.done_points, p.open_count, p.open_points, p.unestimated])}
        />
        <WorkloadBars d={d} />
      </Panel>
      <Panel title="Work mix" intro={`Finished work by type. ${plural(d.mix.bugs_created, "bug")} reported during the sprint, ${d.mix.bugs_done} fixed.`}>
        {d.mix.done.length === 0 ? <p className="empty-report">Nothing was finished.</p> : (
          <BarChart
            label="Finished tickets by type"
            labels={d.mix.done.map((m) => m.type)}
            series={[{ name: "Tickets", values: d.mix.done.map((m) => m.count), tone: 2 }]}
            yTitle="Tickets"
          />
        )}
      </Panel>
    </>
  );
}

function WorkloadBars({ d }: { d: RetroData }) {
  if (d.workload.length === 0) return null;
  return (
    <BarChart
      label="Points per person"
      labels={d.workload.map((p) => p.name)}
      series={[
        { name: "Done", values: d.workload.map((p) => p.done_points), tone: 2 },
        { name: "Open", values: d.workload.map((p) => p.open_points), tone: 5 },
      ]}
      yTitle="Points"
    />
  );
}

function Trend({ d }: { d: RetroData }) {
  const t = d.trend;
  return (
    <Panel
      title="Against the last sprints"
      intro="This sprint read against the closed sprints before it. A single sprint says little; the direction says more."
    >
      {t.length === 0 ? <p className="empty-report">No closed sprint yet to compare with.</p> : (
        <>
          {t.length > 1 && (
            <>
              <LineChart
                label="Say/do ratio, carry-over and scope added over the last sprints"
                labels={t.map((x) => x.name)}
                series={[
                  { name: "Say/do (%)", values: t.map((x) => (x.say_do === null ? null : Math.round(x.say_do * 100))), tone: 2 },
                  { name: "Carry-over (%)", values: t.map((x) => (x.carry_over === null ? null : Math.round(x.carry_over * 100))), tone: 3 },
                  { name: "Scope added (%)", values: t.map((x) => (x.scope_added === null ? null : Math.round(x.scope_added * 100))), tone: 4 },
                ]}
                yTitle="Percent"
              />
              <BarChart
                label="Velocity of the last sprints"
                labels={t.map((x) => x.name)}
                series={[{ name: "Completed points", values: t.map((x) => x.velocity), tone: 0 }]}
                yTitle="Points"
              />
            </>
          )}
          <DataTable
            caption="The last closed sprints"
            columns={["Sprint", "Say/do", "Carry-over", "Scope added", "Velocity"]}
            rows={t.map((x) => [x.name, pct(x.say_do), pct(x.carry_over), pct(x.scope_added), x.velocity])}
          />
        </>
      )}
    </Panel>
  );
}
