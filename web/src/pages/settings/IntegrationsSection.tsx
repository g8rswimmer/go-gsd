import { useEffect, useState, type FormEvent } from "react";
import {
  api,
  canConfigure,
  canManage,
  type GitHubRules,
  type IntakeToken,
  type WebhookDelivery,
  type WebhookEndpoint,
  type Workflow,
} from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, ScrollRegion, errorMessage, fmtTime, useLoad } from "../../ui";

/** GitHub, outbound webhooks, and the intake API: how this project talks to other systems. */
export function IntegrationsSection() {
  const { project, workflow } = useProjectCtx();
  return (
    <section aria-labelledby="integrations-heading">
      <h2 id="integrations-heading">Integrations</h2>
      <GitHubCard projectKey={project.key} workflow={workflow} editable={canConfigure(project)} />
      {canManage(project) ? (
        <>
          <WebhooksCard projectKey={project.key} />
          <IntakeCard projectKey={project.key} />
        </>
      ) : (
        <p className="muted notice-box">Outbound webhooks and intake tokens are managed by project admins.</p>
      )}
    </section>
  );
}

const origin = () => window.location.origin;

// ---- GitHub ----

function GitHubCard({ projectKey, workflow, editable }: { projectKey: string; workflow: Workflow; editable: boolean }) {
  const load = useLoad(() => api.githubRules(projectKey), [projectKey]);
  if (load.error) return <ErrorNote error={load.error} />;
  if (!load.data) return <p className="muted">Loading...</p>;
  return (
    <GitHubForm
      projectKey={projectKey}
      workflow={workflow}
      editable={editable}
      rules={load.data.rules}
      ready={load.data.webhook_ready}
      onSaved={load.reload}
    />
  );
}

function GitHubForm({
  projectKey, workflow, editable, rules, ready, onSaved,
}: {
  projectKey: string; workflow: Workflow; editable: boolean; rules: GitHubRules; ready: boolean; onSaved: () => void;
}) {
  const [opened, setOpened] = useState(rules.on_opened_status_id?.toString() ?? "");
  const [merged, setMerged] = useState(rules.on_merged_status_id?.toString() ?? "");
  const [all, setAll] = useState(rules.close_when_all_merged);
  const [reopen, setReopen] = useState(rules.reopen_on_new_pr);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  // Follow the saved rules (after a save, or clearing them) without remounting, which
  // would lose the confirmation message.
  useEffect(() => {
    setOpened(rules.on_opened_status_id?.toString() ?? "");
    setMerged(rules.on_merged_status_id?.toString() ?? "");
    setAll(rules.close_when_all_merged);
    setReopen(rules.reopen_on_new_pr);
  }, [rules]);

  async function save(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setSaved(false);
    try {
      await api.setGithubRules(projectKey, {
        on_opened_status_id: opened ? Number(opened) : null,
        on_merged_status_id: merged ? Number(merged) : null,
        close_when_all_merged: all && !!merged,
        reopen_on_new_pr: reopen && !!opened,
      });
      setSaved(true);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function clear() {
    setError(null);
    try {
      await api.clearGithubRules(projectKey);
      setSaved(false);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const options = workflow.statuses.map((s) => (<option key={s.id} value={s.id}>{s.name}</option>));
  return (
    <form className="card integration" onSubmit={save} aria-labelledby="github-heading">
      <h3 id="github-heading">GitHub</h3>
      <p className="muted">
        Branches, pull requests, and commits that name a ticket (such as <code>{projectKey}-42</code> in a branch name,
        title, or commit message) are linked to it and shown on the ticket.
        {ready ? " The webhook is switched on." : " The webhook is switched off until the server has GSD_GITHUB_WEBHOOK_SECRET set."}
      </p>
      <details>
        <summary>How to connect a repository</summary>
        <ol>
          <li>In the repository, open Settings, Webhooks, Add webhook.</li>
          <li>Payload URL: <code className="copy">{origin()}/api/v1/integrations/github/webhook</code></li>
          <li>Content type: <code>application/json</code>. Secret: the value of GSD_GITHUB_WEBHOOK_SECRET.</li>
          <li>Events: pull requests, pushes, and branch or tag creation and deletion.</li>
        </ol>
      </details>
      <h4>When a pull request changes</h4>
      <p className="muted small">
        With nothing chosen, links are recorded and no ticket is moved. A rule only ever moves a ticket forward in the workflow
        (an opened pull request never pulls a ticket back from QA), and respects which moves the workflow allows.
      </p>
      <div className="row">
        <Field label="When a pull request is opened, move the ticket to">
          <select disabled={!editable} value={opened} onChange={(e) => setOpened(e.target.value)}>
            <option value="">Leave it where it is</option>
            {options}
          </select>
        </Field>
        <Field label="When it is merged, move the ticket to">
          <select disabled={!editable} value={merged} onChange={(e) => setMerged(e.target.value)}>
            <option value="">Leave it where it is</option>
            {options}
          </select>
        </Field>
      </div>
      <label className="inline-check">
        <input type="checkbox" disabled={!editable || !merged} checked={all && !!merged} onChange={(e) => setAll(e.target.checked)} />
        Wait until every pull request linked to the ticket is merged
      </label>
      <label className="inline-check">
        <input type="checkbox" disabled={!editable || !opened} checked={reopen && !!opened} onChange={(e) => setReopen(e.target.checked)} />
        Reopen a ticket this integration finished if a new pull request opens on it
      </label>
      <ErrorNote error={error} />
      {saved && <p role="status" className="ok">Saved.</p>}
      {editable && (
        <div className="row">
          <button type="submit">Save</button>
          {rules.configured && <button type="button" className="secondary" onClick={() => void clear()}>Only record links</button>}
        </div>
      )}
    </form>
  );
}

// ---- outbound webhooks ----

function WebhooksCard({ projectKey }: { projectKey: string }) {
  const load = useLoad(() => api.webhooks(projectKey), [projectKey]);
  const [url, setUrl] = useState("");
  const [events, setEvents] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [fresh, setFresh] = useState<WebhookEndpoint | null>(null);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      load.reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function add(e: FormEvent) {
    e.preventDefault();
    await run(async () => {
      setFresh(await api.createWebhook(projectKey, url.trim(), events));
      setUrl("");
      setEvents([]);
    });
  }

  if (load.error) return <ErrorNote error={load.error} />;
  if (!load.data) return <p className="muted">Loading...</p>;
  const { items, events: allEvents, can_encrypt } = load.data;
  return (
    <div className="card integration" aria-labelledby="webhooks-heading">
      <h3 id="webhooks-heading">Outbound webhooks</h3>
      <p className="muted">
        Send a signed JSON message to a URL when tickets in this project change. Each delivery carries
        <code> X-GSD-Signature</code>, the HMAC-SHA256 of the body under the endpoint's secret. A delivery that is not answered
        with a 2xx is tried again, with growing waits, up to six times.
      </p>
      {!can_encrypt && (
        <p className="notice-box">
          Webhook secrets cannot be stored yet: the server needs GSD_SECRET_KEY (for example <code>openssl rand -base64 32</code>).
        </p>
      )}
      <ErrorNote error={error} />
      {fresh?.secret && (
        <div className="secret-once" role="status">
          <strong>Signing secret for {fresh.url}</strong>
          <code className="copy">{fresh.secret}</code>
          <span className="muted small">Copy it now. It is not shown again.</span>
          <button type="button" className="secondary" onClick={() => setFresh(null)}>I have copied it</button>
        </div>
      )}
      {items.length === 0 ? (
        <p className="muted">No webhooks yet.</p>
      ) : (
        <ul className="endpoints">
          {items.map((w) => (
            <Endpoint key={w.id} w={w} run={run} />
          ))}
        </ul>
      )}
      <form onSubmit={add} className="webhook-form">
        <Field label="Add a webhook: URL">
          <input required type="url" placeholder="https://example.com/hooks/gsd" maxLength={2000} value={url} onChange={(e) => setUrl(e.target.value)} />
        </Field>
        <fieldset className="checks">
          <legend>Events <span className="muted">(none ticked: all)</span></legend>
          {allEvents.map((ev) => (
            <label key={ev}>
              <input
                type="checkbox"
                checked={events.includes(ev)}
                onChange={() => setEvents((cur) => (cur.includes(ev) ? cur.filter((x) => x !== ev) : [...cur, ev]))}
              /> {ev}
            </label>
          ))}
        </fieldset>
        <button type="submit" disabled={!can_encrypt}>Add webhook</button>
      </form>
    </div>
  );
}

function Endpoint({ w, run }: { w: WebhookEndpoint; run: (a: () => Promise<unknown>) => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const [tick, setTick] = useState(0);
  const deliveries = useLoad(() => (open ? api.deliveries(w.id) : Promise.resolve([] as WebhookDelivery[])), [w.id, open, tick]);
  // Deliveries are sent in the background, so while the log is open it keeps itself current.
  useEffect(() => {
    if (!open) return;
    const timer = window.setInterval(() => setTick((n) => n + 1), 3000);
    return () => window.clearInterval(timer);
  }, [open]);
  return (
    <li className={w.active ? "" : "off"}>
      <div className="endpoint-head">
        <code className="url">{w.url}</code>
        <span className="muted small">{w.events.length === 0 ? "all events" : w.events.join(", ")}{w.active ? "" : " · switched off"}</span>
      </div>
      <div className="row">
        <button type="button" className="secondary" onClick={() => void run(async () => { await api.testWebhook(w.id); setOpen(true); setTick((n) => n + 1); })}>Send a test</button>
        <button type="button" className="secondary" onClick={() => void run(() => api.updateWebhook(w.id, { active: !w.active }))}>
          {w.active ? "Switch off" : "Switch on"}
        </button>
        <button type="button" className="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide deliveries" : "Deliveries"}</button>
        <button type="button" className="secondary danger" onClick={() => { if (window.confirm(`Delete the webhook to ${w.url}?`)) void run(() => api.deleteWebhook(w.id)); }}>
          Delete
        </button>
      </div>
      {open && (
        <div className="deliveries">
          <button type="button" className="secondary" onClick={() => setTick((n) => n + 1)}>Refresh</button>
          {deliveries.error && <ErrorNote error={deliveries.error} />}
          {deliveries.data && deliveries.data.length === 0 && <p className="muted">Nothing sent yet.</p>}
          {deliveries.data && deliveries.data.length > 0 && (
            <ScrollRegion label="Deliveries">
              <table>
                <caption className="sr-only">Deliveries to {w.url}</caption>
                <thead>
                  <tr><th scope="col">When</th><th scope="col">Event</th><th scope="col">Status</th><th scope="col">Answer</th><th scope="col">Tries</th><th scope="col"><span className="sr-only">Actions</span></th></tr>
                </thead>
                <tbody>
                  {deliveries.data.map((d) => (
                    <tr key={d.id}>
                      <th scope="row">{fmtTime(d.created_at)}</th>
                      <td>{d.event}</td>
                      <td><span className={`label delivery-${d.status}`}>{d.status}</span></td>
                      <td>{d.response_code ?? ""} <span className="muted small">{d.error}</span></td>
                      <td>{d.attempts}</td>
                      <td>
                        <button type="button" className="secondary" onClick={() => void run(async () => { await api.redeliver(d.id); setTick((n) => n + 1); })}>
                          Send again
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </ScrollRegion>
          )}
        </div>
      )}
    </li>
  );
}

// ---- intake API ----

function IntakeCard({ projectKey }: { projectKey: string }) {
  const load = useLoad(() => api.intakeTokens(projectKey), [projectKey]);
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [fresh, setFresh] = useState<IntakeToken | null>(null);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      load.reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  if (load.error) return <ErrorNote error={load.error} />;
  if (!load.data) return <p className="muted">Loading...</p>;
  const sample = fresh?.token ?? "gsdi_...";
  return (
    <div className="card integration" aria-labelledby="intake-heading">
      <h3 id="intake-heading">Intake API</h3>
      <p className="muted">
        Let a script or monitoring tool create tickets in {projectKey}. Each request is made with a token and the
        ticket is reported by the "Intake API" account. Send a <code>dedupe_key</code> to keep a repeated alert from
        opening a new ticket every time: a repeat of an open ticket is skipped, or with <code>"on_duplicate": "group"</code> is
        counted and noted on that ticket.
      </p>
      <ErrorNote error={error} />
      {fresh?.token && (
        <div className="secret-once" role="status">
          <strong>Token "{fresh.name}"</strong>
          <code className="copy">{fresh.token}</code>
          <span className="muted small">Copy it now. It is not shown again.</span>
          <button type="button" className="secondary" onClick={() => setFresh(null)}>I have copied it</button>
        </div>
      )}
      {load.data.length === 0 ? (
        <p className="muted">No tokens yet.</p>
      ) : (
        <ul className="endpoints">
          {load.data.map((t) => (
            <li key={t.id}>
              <div className="endpoint-head">
                <strong>{t.name}</strong>
                <span className="muted small">created {fmtTime(t.created_at)} · {t.last_used_at ? `last used ${fmtTime(t.last_used_at)}` : "never used"}</span>
              </div>
              <button type="button" className="secondary danger" onClick={() => { if (window.confirm(`Revoke the token "${t.name}"? Anything using it stops working.`)) void run(() => api.revokeIntakeToken(t.id)); }}>
                Revoke
              </button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="row"
        onSubmit={(e) => {
          e.preventDefault();
          void run(async () => { setFresh(await api.createIntakeToken(projectKey, name.trim())); setName(""); });
        }}
      >
        <Field label="New token: name">
          <input required maxLength={100} placeholder="monitoring" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <button type="submit">Create token</button>
      </form>
      <details>
        <summary>Example request</summary>
        <pre className="copy">{`curl -X POST ${origin()}/api/v1/intake/tickets \\
  -H "Authorization: Bearer ${sample}" \\
  -H "Content-Type: application/json" \\
  -d '{"title": "Disk almost full on db-1", "type": "bug", "priority": "high",
       "dedupe_key": "disk:db-1", "on_duplicate": "group"}'`}</pre>
      </details>
    </div>
  );
}
