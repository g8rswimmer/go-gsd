import { useState } from "react";
import { Link, NavLink, Outlet, useParams } from "react-router-dom";
import { api, canEdit, canViewSettings } from "../api";
import { NewTicketForm } from "../components/NewTicketForm";
import type { ProjectCtx } from "../project";
import { ErrorNote, Modal, useLoad } from "../ui";

/** Header, navigation, and shared data for every page of a project. */
export function ProjectLayout() {
  const { key = "" } = useParams();
  const project = useLoad(() => api.project(key), [key]);
  const workflow = useLoad(() => api.workflow(key), [key]);
  const users = useLoad(() => api.users(), []);
  const teams = useLoad(() => api.teams(), []);
  const components = useLoad(() => api.components(key), [key]);
  const templates = useLoad(() => api.templates(key), [key]);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<string | null>(null);
  const [token, setToken] = useState(0);

  const error = project.error ?? workflow.error ?? users.error ?? components.error ?? templates.error;
  if (error) return <main><ErrorNote error={error} /></main>;
  if (!project.data || !workflow.data || !users.data || !teams.data || !components.data || !templates.data) {
    return <main><p className="muted">Loading...</p></main>;
  }
  const p = project.data;

  const ctx: ProjectCtx = {
    project: p,
    workflow: workflow.data,
    users: users.data,
    teams: teams.data,
    components: components.data,
    templates: templates.data,
    token,
    reloadMeta: () => {
      workflow.reload();
      components.reload();
      templates.reload();
    },
  };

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
        <NavLink to={`/p/${p.key}/tickets`}>All tickets</NavLink>
      </nav>
      {!canEdit(p) && (
        <p className="muted">You can view this project but not change it. Ask a project admin for access.</p>
      )}
      {created && (
        <p role="status" className="ok">
          Created <Link to={`/t/${created}`}>{created}</Link>
        </p>
      )}

      <Outlet context={ctx} />

      {creating && (
        <Modal title="New ticket" onClose={() => setCreating(false)}>
          <NewTicketForm
            project={p}
            users={users.data}
            components={components.data}
            templates={templates.data}
            onCancel={() => setCreating(false)}
            onCreated={(k) => {
              setCreating(false);
              setCreated(k);
              setToken((n) => n + 1);
            }}
          />
        </Modal>
      )}
    </main>
  );
}
