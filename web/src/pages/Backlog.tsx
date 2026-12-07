import { Link, useSearchParams } from "react-router-dom";
import { api } from "../api";
import { TicketFilters, apiQuery } from "../components/TicketFilters";
import { TicketTable } from "../components/TicketTable";
import { useProjectCtx } from "../project";
import { ErrorNote, Field, useLoad } from "../ui";
import { usePagedTickets } from "../usePagedTickets";

/**
 * The Kanban backlog: tickets whose status is on none of the board's columns,
 * kept off the board so planning items do not clutter it.
 */
export function Backlog() {
  const { project, workflow, users, teams, components, token } = useProjectCtx();
  const [params, setParams] = useSearchParams();
  const boards = useLoad(() => api.boards(project.key), [project.key, token]);
  const board = boards.data?.find((b) => String(b.id) === params.get("board")) ?? boards.data?.[0];

  if (boards.error) return <ErrorNote error={boards.error} />;
  if (!board) return <p className="muted">Loading...</p>;

  const mapped = new Set(board.columns.flatMap((c) => c.status_ids));
  const unmapped = workflow.statuses.filter((s) => !mapped.has(s.id));

  return (
    <section>
      <h2>Backlog</h2>
      <p className="muted">
        Tickets in {unmapped.length ? unmapped.map((s) => s.name).join(", ") : "no stages"} are not on the{" "}
        <Link to={`/p/${project.key}`}>{board.name}</Link>.
      </p>
      {boards.data && boards.data.length > 1 && (
        <Field label="Board">
          <select value={board.id} onChange={(e) => {
            const next = new URLSearchParams(params);
            next.set("board", e.target.value);
            setParams(next, { replace: true });
          }}>
            {boards.data.map((b) => (<option key={b.id} value={b.id}>{b.name}</option>))}
          </select>
        </Field>
      )}
      <TicketFilters
        project={project}
        statuses={workflow.statuses}
        users={users}
        teams={teams}
        components={components}
        params={params}
        onChange={(next) => setParams(next, { replace: true })}
      />
      <BacklogTickets boardId={board.id} params={params} token={token} />
    </section>
  );
}

function BacklogTickets({ boardId, params, token }: { boardId: number; params: URLSearchParams; token: number }) {
  const list = usePagedTickets((q) => api.boardBacklog(boardId, q), apiQuery(params), [boardId, token]);
  return (
    <>
      <ErrorNote error={list.error} />
      {!list.loaded && <p className="muted">Loading...</p>}
      {list.loaded && list.tickets.length === 0 && <p className="muted">The backlog is empty.</p>}
      {list.tickets.length > 0 && <TicketTable tickets={list.tickets} />}
      {list.next != null && <button className="secondary" onClick={() => void list.loadMore()}>Load more</button>}
    </>
  );
}
