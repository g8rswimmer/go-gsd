import { Link, NavLink, Outlet, useParams } from "react-router-dom";
import { canConfigure, canViewSettings } from "../../api";
import { useProjectData } from "../../project";
import { ErrorNote } from "../../ui";

/**
 * Project settings: a page of its own, apart from the board, backlog, and ticket
 * list. Its side menu leads back to those pages without presenting them as tabs.
 */
export function SettingsLayout() {
  const { key = "" } = useParams();
  const { ctx, error } = useProjectData(key, 0);

  if (error) return <main><ErrorNote error={error} /></main>;
  if (!ctx) return <main><p className="muted">Loading...</p></main>;
  const { project } = ctx;
  const base = `/p/${project.key}`;

  return (
    <main className="wide board-wide">
      <p className="crumbs">
        <Link to="/">Projects</Link> / <Link to={base}>{project.key}</Link> / Settings
      </p>
      <h1>
        {project.name} <span className="muted">settings</span>
      </h1>
      <div className="settings">
        <div className="side-menus">
          <nav className="side-nav back" aria-label="Back to the project">
            <span className="side-heading">Back to project</span>
            <Link to={base}><span aria-hidden="true">← </span>Board</Link>
            <Link to={`${base}/backlog`}>Backlog</Link>
            <Link to={`${base}/tickets`}>All tickets</Link>
          </nav>
          {canViewSettings(project) && (
            <nav className="side-nav" aria-label="Settings">
              <span className="side-heading">Settings</span>
              <NavLink to={`${base}/settings/access`}>Access</NavLink>
              <NavLink to={`${base}/settings/workflow`}>Workflow</NavLink>
              <NavLink to={`${base}/settings/board`}>Board</NavLink>
              <NavLink to={`${base}/settings/components`}>Components</NavLink>
              <NavLink to={`${base}/settings/templates`}>Templates</NavLink>
              <NavLink to={`${base}/settings/retros`}>Retros</NavLink>
              <NavLink to={`${base}/settings/integrations`}>Integrations</NavLink>
            </nav>
          )}
        </div>
        <div className="settings-body">
          {!canViewSettings(project) ? (
            <p className="muted">
              Settings are available to project members and administrators. Ask a project admin for access.
            </p>
          ) : (
            <>
              {!canConfigure(project) && (
                <p className="muted notice-box">
                  You can see these settings but only maintainers and project admins can change the workflow,
                  board, components, and templates.
                </p>
              )}
              <Outlet context={ctx} />
            </>
          )}
        </div>
      </div>
    </main>
  );
}
