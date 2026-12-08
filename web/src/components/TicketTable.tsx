import type { Ticket } from "../api";
import { TicketLink } from "../ticketLink";
import { DueBadge, PriorityMark, ScrollRegion, StatusBadge, fmtDuration } from "../ui";

export function TicketTable({ tickets }: { tickets: Ticket[] }) {
  return (
    <ScrollRegion label="Tickets">
      <table>
        <thead>
          <tr>
            <th>Key</th>
            <th>Title</th>
            <th>Type</th>
            <th>Stage</th>
            <th>Priority</th>
            <th>Assignee</th>
            <th>Component</th>
            <th>Due</th>
            <th>Pts</th>
          </tr>
        </thead>
        <tbody>
          {tickets.map((t) => (
            <tr key={t.id}>
              <td><TicketLink ticketKey={t.key}>{t.key}</TicketLink></td>
              <td>
                <TicketLink ticketKey={t.key} className="plain-link">{t.title}</TicketLink>
                {t.labels.map((l) => (
                  <span key={l} className="label">{l}</span>
                ))}
              </td>
              <td>{t.type}</td>
              <td>
                <StatusBadge status={t.status} />{" "}
                <span className="muted age" title={`In this stage since ${new Date(t.status_since).toLocaleString()}`}>
                  {fmtDuration(t.status_since)}
                </span>
              </td>
              <td><PriorityMark priority={t.priority} /></td>
              <td>{t.assignee?.name ?? <span className="muted">Unassigned</span>}</td>
              <td>{t.component?.name ?? ""}</td>
              <td><DueBadge ticket={t} /></td>
              <td>{t.points ?? ""}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </ScrollRegion>
  );
}
