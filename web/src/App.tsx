import { useEffect, useState } from "react";

type Status = { version: string; ready: boolean } | "loading" | "error";

async function fetchStatus(): Promise<Status> {
  const [version, ready] = await Promise.all([
    fetch("/api/v1/version").then((r) => r.json() as Promise<{ version: string }>),
    fetch("/readyz").then((r) => r.ok),
  ]);
  return { version: version.version, ready };
}

export function App() {
  const [status, setStatus] = useState<Status>("loading");

  useEffect(() => {
    fetchStatus().then(setStatus, () => setStatus("error"));
  }, []);

  return (
    <main style={{ fontFamily: "system-ui, sans-serif", maxWidth: 640, margin: "4rem auto" }}>
      <h1>go-gsd</h1>
      <p>Get shit done. Phase 0 scaffold: no features yet.</p>
      {status === "loading" && <p>Checking server...</p>}
      {status === "error" && <p role="alert">Cannot reach the server.</p>}
      {typeof status === "object" && (
        <ul>
          <li>Version: {status.version}</li>
          <li>Database: {status.ready ? "ready" : "unavailable"}</li>
        </ul>
      )}
    </main>
  );
}
