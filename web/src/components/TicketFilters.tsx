import { useState, type FormEvent, type ReactNode } from "react";
import { TICKET_TYPES, api, canConfigure, canEdit, type Component, type Project, type SavedFilter, type Status, type Team, type User } from "../api";
import { ErrorNote, Field, Modal, Pin, errorMessage, todayLocal, useLoad } from "../ui";

/** The query parameters that make up a ticket filter (also what a saved filter stores). */
export const FILTER_KEYS = [
  "q", "status_id", "assignee_id", "type", "label", "component_id", "team_id", "epic", "due", "resolved",
] as const;

/** The filter parameters of a URL query, ignoring anything else (such as ?board=). */
export function filterParams(params: URLSearchParams): Record<string, string> {
  const out: Record<string, string> = {};
  for (const k of FILTER_KEYS) {
    const v = params.get(k);
    if (v) out[k] = v;
  }
  return out;
}

/** Builds the API query for a filter: its parameters plus the viewer's local date for due filters. */
export function apiQuery(params: URLSearchParams, extra: Record<string, string> = {}): URLSearchParams {
  const q = new URLSearchParams(filterParams(params));
  if (q.has("due")) q.set("today", todayLocal());
  for (const [k, v] of Object.entries(extra)) q.set(k, v);
  return q;
}

const sameParams = (a: Record<string, string>, b: Record<string, string>) => {
  const ak = Object.keys(a);
  return ak.length === Object.keys(b).length && ak.every((k) => a[k] === b[k]);
};

export function TicketFilters({
  project,
  statuses,
  users,
  teams,
  components,
  params,
  onChange,
  hideStatus = false,
  heading,
}: {
  project: Project;
  statuses: Status[];
  users: User[];
  teams: Team[];
  components: Component[];
  params: URLSearchParams;
  onChange: (next: URLSearchParams) => void;
  hideStatus?: boolean;
  /** A page heading that is pinned together with the filters, so the two never part as the page scrolls. */
  heading?: ReactNode;
}) {
  const epics = useLoad(
    () => api.tickets(project.key, new URLSearchParams({ type: "epic", limit: "100" })).then((r) => r.items),
    [project.key],
  );
  const saved = useLoad(() => api.filters(project.key), [project.key]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const advancedKeys = ["status_id", "component_id", "team_id", "epic", "resolved", "label"];
  const advancedActive = advancedKeys.filter((k) => params.get(k)).length;
  const [more, setMore] = useState(advancedActive > 0);

  const set = (name: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(name, value);
    else next.delete(name);
    onChange(next);
  };

  const current = filterParams(params);
  const active = saved.data?.find((f) => sameParams(f.params, current));
  const hasFilters = Object.keys(current).length > 0;

  function apply(id: string) {
    const f = saved.data?.find((x) => String(x.id) === id);
    const next = new URLSearchParams(params);
    for (const k of FILTER_KEYS) next.delete(k);
    if (f) for (const [k, v] of Object.entries(f.params)) next.set(k, v);
    onChange(next);
  }

  function clear() {
    const next = new URLSearchParams(params);
    for (const k of FILTER_KEYS) next.delete(k);
    onChange(next);
  }

  async function remove(f: SavedFilter) {
    setError(null);
    try {
      await api.deleteFilter(f.id);
      saved.reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const deletable = active && (active.mine || (active.shared && canConfigure(project)));

  return (
    <Pin level="bar">
    {heading}
    <div className="filters-block">
      <form className="row filters" onSubmit={(e) => e.preventDefault()} role="search" aria-label="Filter tickets">
        <Field label="Search">
          <input value={params.get("q") ?? ""} onChange={(e) => set("q", e.target.value)} />
        </Field>
        <Field label="Assignee">
          <select value={params.get("assignee_id") ?? ""} onChange={(e) => set("assignee_id", e.target.value)}>
            <option value="">Anyone</option>
            {users.map((u) => (<option key={u.id} value={u.id}>{u.name}</option>))}
          </select>
        </Field>
        <Field label="Type">
          <select value={params.get("type") ?? ""} onChange={(e) => set("type", e.target.value)}>
            <option value="">Any</option>
            {TICKET_TYPES.map((t) => (<option key={t} value={t}>{t}</option>))}
          </select>
        </Field>
        <Field label="Due">
          <select value={params.get("due") ?? ""} onChange={(e) => set("due", e.target.value)}>
            <option value="">Any</option>
            <option value="overdue">Overdue</option>
            <option value="today">Due today</option>
            <option value="week">Due this week</option>
            <option value="has">Has a due date</option>
            <option value="none">No due date</option>
          </select>
        </Field>
        <Field label="Saved filters">
          <select value={active ? String(active.id) : ""} onChange={(e) => apply(e.target.value)}>
            <option value="">{hasFilters && !active ? "Custom filter" : "None"}</option>
            {saved.data?.filter((f) => f.mine).length ? (
              <optgroup label="My filters">
                {saved.data.filter((f) => f.mine).map((f) => (<option key={f.id} value={f.id}>{f.name}</option>))}
              </optgroup>
            ) : null}
            {saved.data?.filter((f) => !f.mine).length ? (
              <optgroup label="Shared with the project">
                {saved.data.filter((f) => !f.mine).map((f) => (
                  <option key={f.id} value={f.id}>{f.name} ({f.owner.name})</option>
                ))}
              </optgroup>
            ) : null}
          </select>
        </Field>
        <button type="button" className="secondary" aria-expanded={more} aria-controls="more-filters" onClick={() => setMore((m) => !m)}>
          More filters{advancedActive > 0 ? ` (${advancedActive})` : ""}
        </button>
      </form>
      {more && (
        <form id="more-filters" className="row filters" onSubmit={(e) => e.preventDefault()} aria-label="More filters">
          {!hideStatus && (
            <Field label="Status">
              <select value={params.get("status_id") ?? ""} onChange={(e) => set("status_id", e.target.value)}>
                <option value="">Any</option>
                {statuses.map((s) => (<option key={s.id} value={s.id}>{s.name}</option>))}
              </select>
            </Field>
          )}
          <Field label="Component">
            <select value={params.get("component_id") ?? ""} onChange={(e) => set("component_id", e.target.value)}>
              <option value="">Any</option>
              {components.map((c) => (<option key={c.id} value={c.id}>{c.name}</option>))}
            </select>
          </Field>
          <Field label="Team">
            <select value={params.get("team_id") ?? ""} onChange={(e) => set("team_id", e.target.value)}>
              <option value="">Any</option>
              {teams.map((t) => (<option key={t.id} value={t.id}>{t.name}</option>))}
            </select>
          </Field>
          <Field label="Epic">
            <select value={params.get("epic") ?? ""} onChange={(e) => set("epic", e.target.value)}>
              <option value="">Any</option>
              {epics.data?.map((t) => (<option key={t.key} value={t.key}>{t.key} {t.title}</option>))}
            </select>
          </Field>
          <Field label="State">
            <select value={params.get("resolved") ?? ""} onChange={(e) => set("resolved", e.target.value)}>
              <option value="">Any</option>
              <option value="false">Open</option>
              <option value="true">Resolved</option>
            </select>
          </Field>
          <Field label="Label">
            <input value={params.get("label") ?? ""} onChange={(e) => set("label", e.target.value)} />
          </Field>
        </form>
      )}

      <div className="row saved-filters">
        {hasFilters && !active && <button type="button" className="secondary" onClick={() => setSaving(true)}>Save this filter</button>}
        {deletable && <button type="button" className="secondary" onClick={() => remove(active)}>Delete "{active.name}"</button>}
        {hasFilters && <button type="button" className="secondary" onClick={clear}>Clear filters</button>}
      </div>
      <ErrorNote error={error ?? saved.error} />

      {saving && (
        <Modal title="Save filter" onClose={() => setSaving(false)}>
          <SaveFilterForm
            project={project}
            params={current}
            onCancel={() => setSaving(false)}
            onSaved={() => {
              setSaving(false);
              saved.reload();
            }}
          />
        </Modal>
      )}
    </div>
    </Pin>
  );
}

function SaveFilterForm({
  project,
  params,
  onCancel,
  onSaved,
}: {
  project: Project;
  params: Record<string, string>;
  onCancel: () => void;
  onSaved: () => void;
}) {
  const [name, setName] = useState("");
  const [shared, setShared] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      await api.saveFilter(project.key, name, shared, params);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <form onSubmit={submit} className="stack">
      <Field label="Name">
        <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      {canEdit(project) && (
        <label className="check">
          <input type="checkbox" checked={shared} onChange={(e) => setShared(e.target.checked)} />
          Share with everyone in this project
        </label>
      )}
      <p className="muted">
        Keeps: {Object.entries(params).map(([k, v]) => `${k.replace("_id", "")} = ${v}`).join(", ")}
      </p>
      <ErrorNote error={error} />
      <div className="row">
        <button type="submit">Save filter</button>
        <button type="button" className="secondary" onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}
