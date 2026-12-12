import { Link, Outlet, useParams } from "react-router-dom";
import { canConfigure, canViewSettings } from "../../api";
import { useProjectData } from "../../project";
import { ErrorNote, Pin } from "../../ui";

/**
 * Project settings: a page of its own, apart from the board, backlog, and ticket
 * list. The app sidebar holds its section list and leads back to the project.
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
      <Pin level="head">
      <p className="crumbs">
        <Link to="/">Projects</Link> / <Link to={base}>{project.key}</Link> / Settings
      </p>
      <h1>
        {project.name} <span className="muted">settings</span>
      </h1>
      </Pin>
      <div className="settings-page">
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
