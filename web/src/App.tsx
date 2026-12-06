import { BrowserRouter, Link, Navigate, Route, Routes } from "react-router-dom";
import { AuthProvider, useAuth } from "./auth";
import { Login } from "./pages/Login";
import { ProjectPage } from "./pages/ProjectPage";
import { ProjectSettings } from "./pages/ProjectSettings";
import { Projects } from "./pages/Projects";
import { TicketPage } from "./pages/TicketPage";

function Shell() {
  const { user, loading, logout } = useAuth();
  if (loading) return <main><p className="muted">Loading...</p></main>;
  if (!user) return <Login />;

  return (
    <>
      <header className="topbar">
        <Link to="/" className="brand">go-gsd</Link>
        <span className="spacer" />
        <span>{user.name}{user.role === "admin" && <span className="label">admin</span>}</span>
        <button className="secondary" onClick={() => void logout()}>Sign out</button>
      </header>
      <Routes>
        <Route path="/" element={<Projects />} />
        <Route path="/p/:key" element={<ProjectPage />} />
        <Route path="/p/:key/settings" element={<ProjectSettings />} />
        <Route path="/t/:key" element={<TicketPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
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
