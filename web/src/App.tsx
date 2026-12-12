import { useEffect, useRef, useState } from "react";
import { usePinHeight } from "./ui";
import { BrowserRouter, Link, Navigate, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { AuthProvider, useAuth } from "./auth";
import { AppNav, useNavCollapsed } from "./components/AppNav";
import { NotificationBell } from "./components/NotificationBell";
import { Login } from "./pages/Login";
import { Backlog } from "./pages/Backlog";
import { Board } from "./pages/Board";
import { GroomingList } from "./pages/GroomingList";
import { GroomingSessionPage } from "./pages/GroomingSessionPage";
import { RetroList } from "./pages/RetroList";
import { RetroPage } from "./pages/RetroPage";
import { RetroSection } from "./pages/settings/RetroSection";
import { ProjectLayout } from "./pages/ProjectLayout";
import { Projects } from "./pages/Projects";
import { TicketList } from "./pages/TicketList";
import { AccessSection } from "./pages/settings/AccessSection";
import { BoardSection } from "./pages/settings/BoardSection";
import { ComponentsSection } from "./pages/settings/ComponentsSection";
import { SettingsLayout } from "./pages/settings/SettingsLayout";
import { IntegrationsSection } from "./pages/settings/IntegrationsSection";
import { TemplatesSection } from "./pages/settings/TemplatesSection";
import { WorkflowSection } from "./pages/settings/WorkflowSection";
import { Account } from "./pages/Account";
import { People } from "./pages/People";
import { Notifications } from "./pages/Notifications";
import { Reports } from "./pages/Reports";
import { TicketPage } from "./pages/TicketPage";

function Shell() {
  const { user, loading, logout } = useAuth();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [collapsed, setCollapsed] = useNavCollapsed();
  const [drawer, setDrawer] = useState(false);
  const topbar = usePinHeight("--topbar-h");
  useEffect(() => setDrawer(false), [pathname]);
  // A different person signing in starts at the home page, not wherever the
  // previous person left off. The same person signing back in keeps their place.
  const lastUser = useRef<number | null>(null);
  useEffect(() => {
    if (!user) return;
    if (lastUser.current !== null && lastUser.current !== user.id) navigate("/", { replace: true });
    lastUser.current = user.id;
  }, [user, navigate]);
  if (loading) return <main><p className="muted">Loading...</p></main>;
  if (!user) return <Login />;

  return (
    <>
      <a
        href="#main"
        className="skip-link"
        onClick={(e) => {
          e.preventDefault(); // focus the page's main area without changing the URL
          const main = document.querySelector("main");
          if (main) {
            main.setAttribute("tabindex", "-1");
            main.focus();
          }
        }}
      >
        Skip to content
      </a>
      <div className={`app${collapsed ? " collapsed" : ""}${drawer ? " drawer" : ""}`}>
        <AppNav collapsed={collapsed} onCollapse={setCollapsed} onNavigate={() => setDrawer(false)} />
        <div className="scrim" onClick={() => setDrawer(false)} />
        <div className="content">
      <header className="topbar" ref={topbar}>
        <button type="button" className="icon-btn menu-btn" aria-label="Open navigation" onClick={() => setDrawer(true)}>☰</button>
        <span className="spacer" />
        <NotificationBell />
        <span><Link to="/account" className="me">{user.name}</Link>{user.role === "admin" && <span className="label">admin</span>}</span>
        <button className="secondary" onClick={() => void logout()}>Sign out</button>
      </header>
      <Routes>
        <Route path="/" element={<Projects />} />
        <Route path="/p/:key" element={<ProjectLayout />}>
          <Route index element={<Board />} />
          <Route path="backlog" element={<Backlog />} />
          <Route path="grooming" element={<GroomingList />} />
          <Route path="grooming/:sessionID" element={<GroomingSessionPage />} />
          <Route path="retros" element={<RetroList />} />
          <Route path="retros/:retroID" element={<RetroPage />} />
          <Route path="tickets" element={<TicketList />} />
          <Route path="reports" element={<Reports scoped />} />
        </Route>
        <Route path="/reports" element={<main className="wide"><Reports /></main>} />
        <Route path="/notifications" element={<Notifications />} />
        <Route path="/people" element={<People />} />
        <Route path="/account" element={<Account />} />
        <Route path="/p/:key/settings" element={<SettingsLayout />}>
          <Route index element={<Navigate to="access" replace />} />
          <Route path="access" element={<AccessSection />} />
          <Route path="workflow" element={<WorkflowSection />} />
          <Route path="board" element={<BoardSection />} />
          <Route path="components" element={<ComponentsSection />} />
          <Route path="templates" element={<TemplatesSection />} />
          <Route path="retros" element={<RetroSection />} />
          <Route path="integrations" element={<IntegrationsSection />} />
        </Route>
        <Route path="/t/:key" element={<TicketPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
        </div>
      </div>
    </>
  );
}

export function App() {
  return (
    <BrowserRouter>
      <AuthProvider>
        <Shell />
      </AuthProvider>
    </BrowserRouter>
  );
}
