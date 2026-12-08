import { useState, type FormEvent } from "react";
import { CATEGORIES, api, canConfigure, type Category, type Status, type Workflow } from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, ScrollRegion, StatusBadge, errorMessage } from "../../ui";

export function WorkflowSection() {
  const { project, workflow, reloadMeta } = useProjectCtx();
  const editable = canConfigure(project);
  const [error, setError] = useState<string | null>(null);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      reloadMeta();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const move = (index: number, delta: number) => {
    const ids = workflow.statuses.map((s) => s.id);
    const [id] = ids.splice(index, 1);
    ids.splice(index + delta, 0, id);
    return run(() => api.reorderStatuses(project.key, ids));
  };

  return (
    <section aria-labelledby="workflow-heading">
      <h2 id="workflow-heading">Workflow</h2>
      <p className="muted">
        The stages a ticket moves through. The first stage is where new tickets start. A stage's category
        (to do, in progress, done) drives metrics and decides when a ticket counts as resolved.
      </p>
      <ErrorNote error={error} />
      <ScrollRegion label="Statuses">
        <table>
          <thead>
            <tr>
              <th>Order</th>
              <th>Name</th>
              <th>Category</th>
              <th>Reachable from any stage</th>
              <th><span className="sr-only">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            {workflow.statuses.map((s, i) => (
              <tr key={s.id}>
                <td className="nowrap">
                  <button className="secondary icon" disabled={!editable || i === 0} aria-label={`Move ${s.name} up`} onClick={() => void move(i, -1)}>↑</button>{" "}
                  <button className="secondary icon" disabled={!editable || i === workflow.statuses.length - 1} aria-label={`Move ${s.name} down`} onClick={() => void move(i, 1)}>↓</button>
                </td>
                <td>
                  <NameInput
                    key={`${s.id}-${s.name}`}
                    value={s.name}
                    label={`Name of ${s.name}`}
                    disabled={!editable}
                    onSave={(name) => run(() => api.updateStatus(project.key, s.id, { name }))}
                  />
                  {i === 0 && <span className="muted small"> new tickets start here</span>}
                </td>
                <td>
                  <select
                    aria-label={`Category of ${s.name}`}
                    value={s.category}
                    disabled={!editable}
                    onChange={(e) => run(() => api.updateStatus(project.key, s.id, { category: e.target.value as Category }))}
                  >
                    {CATEGORIES.map((c) => (<option key={c.value} value={c.value}>{c.label}</option>))}
                  </select>
                </td>
                <td>
                  <input
                    type="checkbox"
                    aria-label={`${s.name} is reachable from any stage`}
                    checked={s.is_global_target}
                    disabled={!editable}
                    onChange={(e) => run(() => api.updateStatus(project.key, s.id, { is_global_target: e.target.checked }))}
                  />
                </td>
                <td>
                  {editable && (
                    <button
                      className="secondary"
                      onClick={() => {
                        if (window.confirm(`Delete the "${s.name}" stage?`)) void run(() => api.deleteStatus(project.key, s.id));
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
      <p className="muted small">
        A stage can only be deleted when no ticket is in it. Board columns left empty by a deletion are removed.
      </p>
      {editable && <AddStatus onAdd={(name, category, global) => run(() => api.addStatus(project.key, name, category, global))} />}

      <h3>Allowed moves</h3>
      <p className="muted">
        A ticket can move to a stage that is reachable from any stage, or along a move ticked below. Moves are
        one-way: tick both directions to allow going back.
      </p>
      <TransitionMatrix
        key={JSON.stringify([workflow.statuses.map((s) => [s.id, s.is_global_target]), workflow.transitions])}
        workflow={workflow}
        editable={editable}
        onSave={(transitions) => run(() => api.setTransitions(project.key, transitions))}
      />
    </section>
  );
}

function NameInput({ value, label, disabled, onSave }: { value: string; label: string; disabled: boolean; onSave: (v: string) => void }) {
  const [v, setV] = useState(value);
  return (
    <input
      aria-label={label}
      value={v}
      disabled={disabled}
      maxLength={100}
      onChange={(e) => setV(e.target.value)}
      onBlur={() => {
        const t = v.trim();
        if (t && t !== value) onSave(t);
        else setV(value);
      }}
      onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
    />
  );
}

function AddStatus({ onAdd }: { onAdd: (name: string, category: Category, global: boolean) => Promise<void> | void }) {
  const [name, setName] = useState("");
  const [category, setCategory] = useState<Category>("in_progress");
  const [global, setGlobal] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    await onAdd(name.trim(), category, global);
    setName("");
  }
  return (
    <form onSubmit={submit} className="row card">
      <Field label="New stage">
        <input required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Category">
        <select value={category} onChange={(e) => setCategory(e.target.value as Category)}>
          {CATEGORIES.map((c) => (<option key={c.value} value={c.value}>{c.label}</option>))}
        </select>
      </Field>
      <label className="check">
        <input type="checkbox" checked={global} onChange={(e) => setGlobal(e.target.checked)} />
        Reachable from any stage
      </label>
      <button type="submit">Add stage</button>
    </form>
  );
}

function TransitionMatrix({ workflow, editable, onSave }: { workflow: Workflow; editable: boolean; onSave: (t: { from_status_id: number; to_status_id: number }[]) => Promise<void> | void }) {
  const keyOf = (from: number, to: number) => `${from}:${to}`;
  const initial = new Set(workflow.transitions.map((t) => keyOf(t.from_status_id, t.to_status_id)));
  const [selected, setSelected] = useState(initial);
  const dirty = selected.size !== initial.size || [...selected].some((k) => !initial.has(k));

  const toggle = (k: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(k)) next.delete(k);
      else next.add(k);
      return next;
    });

  return (
    <>
      <ScrollRegion label="Transitions">
        <table className="matrix">
          <thead>
            <tr>
              <th scope="col">From \ To</th>
              {workflow.statuses.map((s: Status) => (<th scope="col" key={s.id}>{s.name}</th>))}
            </tr>
          </thead>
          <tbody>
            {workflow.statuses.map((from) => (
              <tr key={from.id}>
                <th scope="row"><StatusBadge status={from} /></th>
                {workflow.statuses.map((to) => {
                  if (from.id === to.id) return <td key={to.id} className="muted center" aria-label="same stage">–</td>;
                  if (to.is_global_target) {
                    return (
                      <td key={to.id} className="center">
                        <input type="checkbox" checked disabled aria-label={`${from.name} to ${to.name}: allowed, ${to.name} is reachable from any stage`} />
                      </td>
                    );
                  }
                  const k = keyOf(from.id, to.id);
                  return (
                    <td key={to.id} className="center">
                      <input
                        type="checkbox"
                        aria-label={`Allow moving from ${from.name} to ${to.name}`}
                        checked={selected.has(k)}
                        disabled={!editable}
                        onChange={() => toggle(k)}
                      />
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </ScrollRegion>
      {editable && (
        <div className="row">
          <button
            disabled={!dirty}
            onClick={() =>
              void onSave([...selected].map((k) => {
                const [from, to] = k.split(":").map(Number);
                return { from_status_id: from, to_status_id: to };
              }))
            }
          >
            Save allowed moves
          </button>
          {dirty && <button className="secondary" onClick={() => setSelected(new Set(initial))}>Discard changes</button>}
        </div>
      )}
    </>
  );
}
