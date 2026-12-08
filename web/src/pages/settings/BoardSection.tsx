import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { api, canConfigure, type Board, type Workflow } from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, ScrollRegion, StatusBadge, errorMessage, useLoad } from "../../ui";

interface Col {
  key: string; // stable client key; new columns have no id yet
  id?: number;
  name: string;
  wip: string; // text so the field can be empty
}

export function BoardSection() {
  const { project, workflow } = useProjectCtx();
  const editable = canConfigure(project);
  const [tick, setTick] = useState(0);
  const boards = useLoad(() => api.boards(project.key), [project.key, tick]);
  const [selected, setSelected] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [newName, setNewName] = useState("");
  const [newType, setNewType] = useState<"kanban" | "scrum">("kanban");

  if (boards.error) return <ErrorNote error={boards.error} />;
  if (!boards.data) return <p className="muted">Loading...</p>;
  const board = boards.data.find((b) => b.id === selected) ?? boards.data[0];
  const reload = () => setTick((n) => n + 1);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  async function create(e: FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      const b = await api.createBoard(project.key, newName.trim(), newType);
      setNewName("");
      setSelected(b.id);
      reload();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section aria-labelledby="board-heading">
      <h2 id="board-heading">Board</h2>
      <p className="muted">
        Choose which stages appear as columns, group stages into one column, and set advisory WIP limits.
        Stages that are on no column make up the backlog. WIP limits only warn; they never block a move.
      </p>
      <ErrorNote error={error} />
      <div className="row">
        <Field label="Board">
          <select value={board.id} onChange={(e) => setSelected(Number(e.target.value))}>
            {boards.data.map((b) => (<option key={b.id} value={b.id}>{b.name} ({b.type})</option>))}
          </select>
        </Field>
        {editable && <BoardName key={`${board.id}-${board.name}`} board={board} onRename={(name) => run(() => api.renameBoard(board.id, name))} />}
        {editable && boards.data.length > 1 && (
          <button
            className="secondary"
            onClick={() => {
              if (window.confirm(`Delete the board "${board.name}"?`)) {
                setSelected(null);
                void run(() => api.deleteBoard(board.id));
              }
            }}
          >
            Delete board
          </button>
        )}
      </div>
      <ColumnEditor
        key={`${board.id}-${JSON.stringify(board.columns)}-${workflow.statuses.length}`}
        board={board}
        workflow={workflow}
        editable={editable}
        onSaved={reload}
      />
      <CycleStatuses key={`${board.id}-${board.cycle_time_status_ids.join(",")}`} board={board} workflow={workflow} editable={editable} onSaved={reload} />
      {editable && (
        <form onSubmit={create} className="row card">
          <Field label="New board">
            <input required maxLength={100} value={newName} onChange={(e) => setNewName(e.target.value)} />
          </Field>
          <Field label="Type">
            <select value={newType} onChange={(e) => setNewType(e.target.value as "kanban" | "scrum")}>
              <option value="kanban">Kanban (continuous flow)</option>
              <option value="scrum">Scrum (shows the active sprint)</option>
            </select>
          </Field>
          <button type="submit">Create board</button>
        </form>
      )}
    </section>
  );
}

function BoardName({ board, onRename }: { board: Board; onRename: (name: string) => void }) {
  const [name, setName] = useState(board.name);
  return (
    <Field label="Rename">
      <input
        value={name}
        maxLength={100}
        onChange={(e) => setName(e.target.value)}
        onBlur={() => (name.trim() && name.trim() !== board.name ? onRename(name.trim()) : setName(board.name))}
        onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
      />
    </Field>
  );
}

function ColumnEditor({ board, workflow, editable, onSaved }: { board: Board; workflow: Workflow; editable: boolean; onSaved: () => void }) {
  const { project } = useProjectCtx();
  const [cols, setCols] = useState<Col[]>(() =>
    board.columns.map((c) => ({ key: `c${c.id}`, id: c.id, name: c.name, wip: c.wip_limit === null ? "" : String(c.wip_limit) })),
  );
  const [mapping, setMapping] = useState<Record<number, string>>(() => {
    const m: Record<number, string> = {};
    for (const s of workflow.statuses) m[s.id] = "";
    for (const c of board.columns) for (const id of c.status_ids) m[id] = `c${c.id}`;
    return m;
  });
  const [counter, setCounter] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  const update = (key: string, patch: Partial<Col>) => setCols((cs) => cs.map((c) => (c.key === key ? { ...c, ...patch } : c)));
  const shift = (i: number, d: number) =>
    setCols((cs) => {
      const next = [...cs];
      const [c] = next.splice(i, 1);
      next.splice(i + d, 0, c);
      return next;
    });
  const remove = (key: string) => {
    setCols((cs) => cs.filter((c) => c.key !== key));
    setMapping((m) => Object.fromEntries(Object.entries(m).map(([id, k]) => [id, k === key ? "" : k])));
  };

  async function save() {
    setError(null);
    setSaved(false);
    const columns = cols.map((c) => ({
      ...(c.id !== undefined ? { id: c.id } : {}),
      name: c.name.trim(),
      wip_limit: c.wip.trim() === "" ? null : Number(c.wip),
      status_ids: workflow.statuses.filter((s) => mapping[s.id] === c.key).map((s) => s.id),
    }));
    const empty = columns.find((c) => c.status_ids.length === 0);
    if (empty) {
      setError(`The column "${empty.name || "(unnamed)"}" has no stages. Assign a stage to it or remove it.`);
      return;
    }
    try {
      await api.setColumns(board.id, columns);
      setSaved(true);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <>
      <h3>Columns</h3>
      <ScrollRegion label="Columns">
        <table>
          <thead>
            <tr>
              <th>Order</th>
              <th>Name</th>
              <th>WIP limit</th>
              <th><span className="sr-only">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            {cols.map((c, i) => (
              <tr key={c.key}>
                <td className="nowrap">
                  <button className="secondary icon" disabled={!editable || i === 0} aria-label={`Move column ${c.name} left`} onClick={() => shift(i, -1)}>←</button>{" "}
                  <button className="secondary icon" disabled={!editable || i === cols.length - 1} aria-label={`Move column ${c.name} right`} onClick={() => shift(i, 1)}>→</button>
                </td>
                <td>
                  <input aria-label={`Name of column ${c.name}`} value={c.name} disabled={!editable} maxLength={100} onChange={(e) => update(c.key, { name: e.target.value })} />
                </td>
                <td>
                  <input
                    aria-label={`WIP limit of ${c.name}`}
                    type="number"
                    min={1}
                    max={999}
                    placeholder="None"
                    value={c.wip}
                    disabled={!editable}
                    onChange={(e) => update(c.key, { wip: e.target.value })}
                  />
                </td>
                <td>{editable && <button className="secondary" onClick={() => remove(c.key)}>Remove</button>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </ScrollRegion>
      {editable && (
        <button
          className="secondary"
          onClick={() => {
            setCols((cs) => [...cs, { key: `n${counter}`, name: "New column", wip: "" }]);
            setCounter((n) => n + 1);
          }}
        >
          Add column
        </button>
      )}

      <h3>Stages on this board</h3>
      <ScrollRegion label="Cycle-time statuses">
        <table>
          <thead>
            <tr>
              <th>Stage</th>
              <th>Shown in column</th>
            </tr>
          </thead>
          <tbody>
            {workflow.statuses.map((s) => (
              <tr key={s.id}>
                <td><StatusBadge status={s} /></td>
                <td>
                  <select
                    aria-label={`Column for ${s.name}`}
                    value={mapping[s.id] ?? ""}
                    disabled={!editable}
                    onChange={(e) => setMapping((m) => ({ ...m, [s.id]: e.target.value }))}
                  >
                    <option value="">Backlog (not on the board)</option>
                    {cols.map((c) => (<option key={c.key} value={c.key}>{c.name || "(unnamed)"}</option>))}
                  </select>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </ScrollRegion>
      <ErrorNote error={error} />
      {saved && <p role="status" className="ok">Board saved. <Link to={`/p/${project.key}`}>Open the board</Link></p>}
      {editable && <button onClick={() => void save()}>Save board</button>}
    </>
  );
}

/** Which stages start the cycle-time clock (FR-55). */
function CycleStatuses({ board, workflow, editable, onSaved }: { board: Board; workflow: Workflow; editable: boolean; onSaved: () => void }) {
  const defaults = workflow.statuses.filter((s) => s.category === "in_progress");
  const [chosen, setChosen] = useState<number[]>(board.cycle_time_status_ids);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const usingDefault = chosen.length === 0;

  async function save(ids: number[]) {
    setError(null);
    setSaved(false);
    try {
      await api.setCycleStatuses(board.id, ids);
      setSaved(true);
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <fieldset className="card cycle-statuses">
      <legend>Cycle time</legend>
      <p className="muted">
        Cycle time runs from the first time a ticket enters one of these stages until it is done. By default that is every in-progress stage
        ({defaults.map((s) => s.name).join(", ") || "none"}). Choose fewer to measure, say, only review.
        The reports use the project&apos;s oldest board unless you pick another.
      </p>
      <div className="checks">
        {workflow.statuses.map((s) => (
          <label key={s.id}>
            <input
              type="checkbox"
              disabled={!editable}
              checked={chosen.includes(s.id)}
              onChange={() => {
                setSaved(false);
                setChosen((c) => (c.includes(s.id) ? c.filter((x) => x !== s.id) : [...c, s.id]));
              }}
            />{" "}
            <StatusBadge status={s} />
          </label>
        ))}
      </div>
      {usingDefault && <p className="muted small">Nothing ticked: the default applies.</p>}
      <ErrorNote error={error} />
      {saved && <p role="status" className="ok">Saved.</p>}
      {editable && (
        <div className="row">
          <button type="button" onClick={() => void save(chosen)}>Save cycle-time stages</button>
          {!usingDefault && <button type="button" className="secondary" onClick={() => { setChosen([]); void save([]); }}>Use the default</button>}
        </div>
      )}
    </fieldset>
  );
}
