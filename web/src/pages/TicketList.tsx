import { useSearchParams } from "react-router-dom";
import { api } from "../api";
import { TicketFilters, apiQuery } from "../components/TicketFilters";
import { TicketTable } from "../components/TicketTable";
import { useProjectCtx } from "../project";
import { ErrorNote } from "../ui";
import { usePagedTickets } from "../usePagedTickets";

/** Every ticket in the project, filterable. */
export function TicketList() {
  const { project, workflow, users, teams, components, token } = useProjectCtx();
  const [params, setParams] = useSearchParams();
  const list = usePagedTickets((q) => api.tickets(project.key, q), apiQuery(params), [project.key, token]);

  return (
    <section>
      <h2>All tickets</h2>
      <TicketFilters
        project={project}
        statuses={workflow.statuses}
        users={users}
        teams={teams}
        components={components}
        params={params}
        onChange={(next) => setParams(next, { replace: true })}
      />
      <ErrorNote error={list.error} />
      {!list.loaded && <p className="muted">Loading...</p>}
      {list.loaded && list.tickets.length === 0 && <p className="muted">No tickets match.</p>}
      {list.tickets.length > 0 && <TicketTable tickets={list.tickets} />}
      {list.next != null && <button className="secondary" onClick={() => void list.loadMore()}>Load more</button>}
    </section>
  );
}
