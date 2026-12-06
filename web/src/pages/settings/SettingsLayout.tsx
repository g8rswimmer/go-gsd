import { NavLink, Outlet } from "react-router-dom";
import { canConfigure, canViewSettings } from "../../api";
import { useProjectCtx } from "../../project";

export function SettingsLayout() {
  const ctx = useProjectCtx();
  const { project } = ctx;
  if (!canViewSettings(project)) {
    return (
      <p className="muted">
        Settings are available to project members and administrators. Ask a project admin for access.
      </p>
    );
  }
  const base = `/p/${project.key}/settings`;
  return (
    <div className="settings">
      <nav className="side-nav" aria-label="Settings">
        <NavLink to={`${base}/access`}>Access</NavLink>
        <NavLink to={`${base}/workflow`}>Workflow</NavLink>
        <NavLink to={`${base}/board`}>Board</NavLink>
        <NavLink to={`${base}/components`}>Components</NavLink>
        <NavLink to={`${base}/templates`}>Templates</NavLink>
      </nav>
      <div className="settings-body">
        {!canConfigure(project) && (
          <p className="muted notice-box">
            You can see these settings but only maintainers and project admins can change the workflow, board,
            components, and templates.
          </p>
        )}
        <Outlet context={ctx} />
      </div>
    </div>
  );
}
