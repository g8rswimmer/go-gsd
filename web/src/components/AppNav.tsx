import { useEffect, useState, type ReactNode } from "react";
import { Link, NavLink, matchPath, useLocation, useNavigate } from "react-router-dom";
import { api, canViewSettings } from "../api";
import { useAuth } from "../auth";
import { useLoad } from "../ui";

export const REPORT_VIEWS = [
  { id: "flow", label: "Flow" },
  { id: "bottlenecks", label: "Bottlenecks" },
  { id: "sprints", label: "Sprints" },
  { id: "work", label: "Work" },
  { id: "delivery", label: "Delivery" },
] as const;

const SETTINGS = [
  { id: "access", label: "Access" },
  { id: "workflow", label: "Workflow" },
  { id: "board", label: "Board" },
  { id: "components", label: "Components" },
  { id: "templates", label: "Templates" },
  { id: "retros", label: "Retros" },
  { id: "integrations", label: "Integrations" },
];

const COLLAPSED_KEY = "gsd:nav-collapsed";

/** The project the current page belongs to, read from the URL. A ticket page's key leads with its project. */
function projectKeyOf(pathname: string): string | null {
  const proj = matchPath({ path: "/p/:key/*", end: false }, pathname);
  if (proj?.params.key) return proj.params.key;
  const ticket = matchPath("/t/:key", pathname)?.params.key;
  return ticket?.match(/^(.+)-\d+$/)?.[1] ?? null;
}

export function useNavCollapsed(): [boolean, (v: boolean) => void] {
  const [collapsed, set] = useState(() => {
    try {
      return localStorage.getItem(COLLAPSED_KEY) === "1";
    } catch {
      return false;
    }
  });
  const update = (v: boolean) => {
    set(v);
    try {
      localStorage.setItem(COLLAPSED_KEY, v ? "1" : "0");
    } catch {
      // the choice just won't be remembered
    }
  };
  return [collapsed, update];
}

function Item({ to, icon, label, end }: { to: string; icon: string; label: string; end?: boolean }) {
  return (
    <NavLink to={to} end={end} title={label}>
      <span className="ico" aria-hidden="true">{icon}</span>
      <span className="nav-text">{label}</span>
    </NavLink>
  );
}

/** A heading that opens a list of views beneath it. Opens by itself when the page is inside it. */
function Group({
  icon, label, active, open, onToggle, children,
}: {
  icon: string; label: string; active: boolean; open: boolean; onToggle: () => void; children: ReactNode;
}) {
  return (
    <>
      <button type="button" className={`group-btn${active ? " parent-active" : ""}`} aria-expanded={open} title={label} onClick={onToggle}>
        <span className="ico" aria-hidden="true">{icon}</span>
        <span className="nav-text">{label}</span>
        <span className="chev" aria-hidden="true">▶</span>
      </button>
      {open && <div className="children">{children}</div>}
    </>
  );
}

/**
 * The app's navigation: workspace pages, then the current project's pages when
 * there is one. It collapses to an icon rail, and on narrow screens it is a
 * drawer that App opens from the top bar.
 */
export function AppNav({
  collapsed, onCollapse, onNavigate,
}: { collapsed: boolean; onCollapse: (v: boolean) => void; onNavigate: () => void }) {
  const { user } = useAuth();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const key = projectKeyOf(pathname);
  const base = key ? `/p/${key}` : "";
  const projects = useLoad(() => api.projects(), []);
  const project = useLoad(() => (key ? api.project(key) : Promise.resolve(null)), [key]);

  const inReports = pathname === "/reports";
  const inProjectReports = key !== null && pathname === `${base}/reports`;
  const inSettings = key !== null && pathname.startsWith(`${base}/settings`);
  const [open, setOpen] = useState<Record<string, boolean>>({});
  // Arriving inside a group opens it; the person can still close it by hand afterwards.
  useEffect(() => {
    setOpen((o) => ({ ...o, all: o.all || inReports, reports: o.reports || inProjectReports, settings: o.settings || inSettings }));
  }, [inReports, inProjectReports, inSettings]);
  const toggle = (g: string) => {
    if (collapsed) onCollapse(false);
    setOpen((o) => ({ ...o, [g]: !o[g] }));
  };

  const tab = new URLSearchParams(search).get("tab") ?? "flow";
  // Moving between report views keeps the filter in the URL.
  const reportLink = (path: string, id: string) => {
    const next = new URLSearchParams(path === pathname ? search : "");
    next.set("tab", id);
    return `${path}?${next.toString()}`;
  };
  const reportViews = (path: string, active: boolean) =>
    REPORT_VIEWS.map((v) => (
      <Link key={v.id} to={reportLink(path, v.id)} className={active && tab === v.id ? "active" : undefined} aria-current={active && tab === v.id ? "page" : undefined}>
        {v.label}
      </Link>
    ));

  return (
    <aside className="sidebar" aria-label="Main">
      <div className="side-head">
        <Link to="/" className="brand">go-gsd</Link>
        <button
          type="button"
          className="icon-btn collapse-btn"
          aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
          aria-expanded={!collapsed}
          onClick={() => onCollapse(!collapsed)}
        >
          {collapsed ? "»" : "«"}
        </button>
      </div>
      <nav className="side-nav" aria-label="Navigation" onClick={(e) => (e.target as HTMLElement).closest("a") && onNavigate()}>
        <span className="side-heading">Workspace</span>
        <Item to="/" icon="◫" label="Projects" end />
        <Group icon="◧" label="All-project reports" active={inReports} open={!!open.all} onToggle={() => toggle("all")}>
          {reportViews("/reports", inReports)}
        </Group>
        {user?.role === "admin" && <Item to="/people" icon="☺" label="People" />}

        {key && (
          <>
            <span className="side-heading">Project</span>
            <div className="project-switch">
              <select
                aria-label="Switch project"
                value={key}
                onChange={(e) => {
                  navigate(`/p/${e.target.value}`);
                  onNavigate();
                }}
              >
                {(projects.data ?? []).map((p) => (
                  <option key={p.key} value={p.key}>{p.key} · {p.name}</option>
                ))}
                {!(projects.data ?? []).some((p) => p.key === key) && <option value={key}>{key}</option>}
              </select>
            </div>
            <Item to={base} icon="▦" label="Board" end />
            <Item to={`${base}/backlog`} icon="☰" label="Backlog" />
            <Item to={`${base}/grooming`} icon="◔" label="Grooming" />
            <Item to={`${base}/retros`} icon="↻" label="Retros" />
            <Item to={`${base}/tickets`} icon="▤" label="All tickets" />
            <Group icon="◧" label="Project reports" active={inProjectReports} open={!!open.reports} onToggle={() => toggle("reports")}>
              {reportViews(`${base}/reports`, inProjectReports)}
            </Group>
            {project.data && canViewSettings(project.data) && (
              <Group icon="⚙" label="Settings" active={inSettings} open={!!open.settings} onToggle={() => toggle("settings")}>
                {SETTINGS.map((s) => (
                  <NavLink key={s.id} to={`${base}/settings/${s.id}`}>{s.label}</NavLink>
                ))}
              </Group>
            )}
          </>
        )}
      </nav>
    </aside>
  );
}
