import { useState } from "react";
import { Link, NavLink, Outlet, useParams, useSearchParams } from "react-router-dom";
import { canEdit, canViewSettings } from "../api";
import { NewTicketForm } from "../components/NewTicketForm";
import { useProjectData } from "../project";
import { TICKET_PARAM, TicketLink, useCloseTicket } from "../ticketLink";
import { ErrorNote, Modal } from "../ui";
import { TicketDetail } from "./TicketPage";

/**
 * Header, navigation, and shared data for the project's working pages: the
 * board, the backlog, and the ticket list. (Settings is its own page.) A ticket
 * named in ?ticket= opens in a modal over whichever page is showing.
 */
export function ProjectLayout() {
  const { key = "" } = useParams();
  const [params] = useSearchParams();
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<string | null>(null);
  const [token, setToken] = useState(0);
  const closeTicket = useCloseTicket();
  const { ctx, error } = useProjectData(key, token);

  if (error) return <main><ErrorNote error={error} /></main>;
  if (!ctx) return <main><p className="muted">Loading...</p></main>;
  const p = ctx.project;
  const openKey = params.get(TICKET_PARAM);
  const bump = () => setToken((n) => n + 1);

  return (
    <main className="wide board-wide">
      <p className="crumbs"><Link to="/">Projects</Link> / {p.key}</p>
      <div className="page-head">
        <h1>
          {p.name} <span className="muted">({p.key})</span>
        </h1>
        <div className="actions">
          {canEdit(p) && (
            <button onClick={() => { setCreated(null); setCreating(true); }}>New ticket</button>
          )}
          {canViewSettings(p) && <Link className="button" to={`/p/${p.key}/settings`}>Settings</Link>}
        </div>
      </div>
      <nav className="subnav" aria-label="Project">
        <NavLink to={`/p/${p.key}`} end>Board</NavLink>
        <NavLink to={`/p/${p.key}/backlog`}>Backlog</NavLink>
        <NavLink to={`/p/${p.key}/grooming`}>Grooming</NavLink>
        <NavLink to={`/p/${p.key}/retros`}>Retros</NavLink>
        <NavLink to={`/p/${p.key}/tickets`}>All tickets</NavLink>
        <NavLink to={`/p/${p.key}/reports`}>Reports</NavLink>
      </nav>
      {!canEdit(p) && (
        <p className="muted">You can view this project but not change it. Ask a project admin for access.</p>
      )}
      {created && (
        <p role="status" className="ok">
          Created <TicketLink ticketKey={created}>{created}</TicketLink>
        </p>
      )}

      <Outlet context={ctx} />

      {creating && (
        <Modal title="New ticket" onClose={() => setCreating(false)}>
          <NewTicketForm
            project={p}
            users={ctx.users}
            components={ctx.components}
            templates={ctx.templates}
            onCancel={() => setCreating(false)}
            onCreated={(k) => {
              setCreating(false);
              setCreated(k);
              bump();
            }}
          />
        </Modal>
      )}

      {openKey && !creating && (
        <TicketDetail
          key={openKey}
          variant="modal"
          ticketKey={openKey}
          project={p}
          workflow={ctx.workflow}
          users={ctx.users}
          components={ctx.components}
          onClose={closeTicket}
          onChanged={bump}
        />
      )}
    </main>
  );
}
