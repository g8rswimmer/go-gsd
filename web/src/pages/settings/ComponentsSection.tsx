import { useState, type FormEvent } from "react";
import { api, canConfigure, type Component } from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, ScrollRegion, errorMessage } from "../../ui";

export function ComponentsSection() {
  const { project, components, teams, reloadMeta } = useProjectCtx();
  const editable = canConfigure(project);
  const [error, setError] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [team, setTeam] = useState("");

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      reloadMeta();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function add(e: FormEvent) {
    e.preventDefault();
    await run(async () => {
      await api.createComponent(project.key, name.trim(), team ? Number(team) : null);
      setName("");
      setTeam("");
    });
  }

  return (
    <section aria-labelledby="components-heading">
      <h2 id="components-heading">Components</h2>
      <p className="muted">
        A component groups tickets, such as a service or an area of the product, and names the team that owns it.
        A ticket in a component belongs to that team automatically.
      </p>
      <ErrorNote error={error} />
      {components.length === 0 ? (
        <p className="muted">No components yet.</p>
      ) : (
        <ScrollRegion label="Components">
          <table>
            <thead>
              <tr>
                <th>Name</th>
                <th>Owning team</th>
                <th><span className="sr-only">Actions</span></th>
              </tr>
            </thead>
            <tbody>
              {components.map((c) => (
                <tr key={c.id}>
                  <td>
                    <NameInput key={`${c.id}-${c.name}`} component={c} disabled={!editable} onSave={(n) => run(() => api.updateComponent(c.id, { name: n }))} />
                  </td>
                  <td>
                    <select
                      aria-label={`Owning team of ${c.name}`}
                      value={c.owner_team?.id ?? ""}
                      disabled={!editable}
                      onChange={(e) => run(() => api.updateComponent(c.id, { owner_team_id: e.target.value ? Number(e.target.value) : null }))}
                    >
                      <option value="">No owner</option>
                      {teams.map((t) => (<option key={t.id} value={t.id}>{t.name}</option>))}
                    </select>
                  </td>
                  <td>
                    {editable && (
                      <button
                        className="secondary"
                        onClick={() => {
                          if (window.confirm(`Delete the component "${c.name}"? Its tickets keep existing but lose the component.`)) {
                            void run(() => api.deleteComponent(c.id));
                          }
                        }}
                      >
                        Delete
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      )}
      {editable && (
        <form onSubmit={add} className="row card">
          <Field label="New component">
            <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="Owning team">
            <select value={team} onChange={(e) => setTeam(e.target.value)}>
              <option value="">No owner</option>
              {teams.map((t) => (<option key={t.id} value={t.id}>{t.name}</option>))}
            </select>
          </Field>
          <button type="submit">Add component</button>
        </form>
      )}
    </section>
  );
}

function NameInput({ component, disabled, onSave }: { component: Component; disabled: boolean; onSave: (n: string) => void }) {
  const [v, setV] = useState(component.name);
  return (
    <input
      aria-label={`Name of ${component.name}`}
      value={v}
      disabled={disabled}
      maxLength={100}
      onChange={(e) => setV(e.target.value)}
      onBlur={() => (v.trim() && v.trim() !== component.name ? onSave(v.trim()) : setV(component.name))}
      onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
    />
  );
}
