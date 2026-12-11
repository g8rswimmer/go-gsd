import { useEffect, useState, type FormEvent } from "react";
import { api, type ActionState, type Retro, type RetroAction } from "../api";
import { useProjectCtx } from "../project";
import { TicketLink } from "../ticketLink";
import { ErrorNote, Field, Modal, StatusBadge, errorMessage, fmtDate, fmtTime, todayLocal, useLoad } from "../ui";

const plural = (n: number, one: string) => `${n} ${n === 1 ? one : one + "s"}`;

const STATE_LABEL: Record<ActionState, string> = { done: "Done", done_late: "Done late", open: "Open", overdue: "Overdue" };

function StateBadge({ state }: { state: ActionState }) {
  return <span className={`badge action-${state}`}>{STATE_LABEL[state]}</span>;
}

function ActionTable({ items, caption, onRemove }: { items: RetroAction[]; caption: string; onRemove?: (a: RetroAction) => void }) {
  return (
    <table className="data">
      <caption className="sr-only">{caption}</caption>
      <thead>
        <tr>
          <th scope="col">Action</th>
          <th scope="col">Owner</th>
          <th scope="col">Due</th>
          <th scope="col">Where it stands</th>
          {onRemove && <th scope="col"><span className="sr-only">Remove</span></th>}
        </tr>
      </thead>
      <tbody>
        {items.map((a) => (
          <tr key={a.key}>
            <th scope="row">
              <TicketLink ticketKey={a.key}>{a.key}</TicketLink> <span className="muted">{a.title}</span>
              {a.from_card && <span className="small muted block">From the card “{a.from_card}”</span>}
            </th>
            <td>{a.assignee?.name ?? "Nobody"}</td>
            <td>{a.due_date ? fmtDate(a.due_date) : "No date"}</td>
            <td>
              <StateBadge state={a.state} /> <StatusBadge status={a.status} />
              {a.sprint && <span className="small muted block">In {a.sprint}</span>}
            </td>
            {onRemove && (
              <td>
                <button type="button" className="secondary" aria-label={`Remove ${a.key} from this retro`} onClick={() => onRemove(a)}>Remove</button>
              </td>
            )}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** Step 2: how the last retro's actions went, before looking at this sprint. */
export function PreviousActionsStep({ retroId }: { retroId: number }) {
  const prev = useLoad(() => api.previousActions(retroId), [retroId]);
  if (prev.error) return <ErrorNote error={prev.error} />;
  const p = prev.data;
  if (!p) return <p className="muted">Loading...</p>;
  if (!p.retro) {
    return <p className="prose">This project has no earlier retro, so there are no actions to review yet.</p>;
  }
  const done = p.items.filter((a) => a.state === "done" || a.state === "done_late").length;
  const late = p.items.filter((a) => a.state === "overdue").length;
  return (
    <div className="stack">
      <section aria-labelledby="prev-heading">
        <h3 id="prev-heading" className="section-title">Actions from the {p.retro.sprint} retro</h3>
        {p.items.length === 0 ? (
          <p className="muted">That retro agreed no actions.</p>
        ) : (
          <>
            <p role="status">
              <strong>{done} of {plural(p.items.length, "action")}</strong> done{late > 0 && <>, {late} overdue</>}.
              Start here: what got done, what slipped, and why?
            </p>
            <ActionTable items={p.items} caption={`Actions agreed in the ${p.retro.sprint} retro`} />
          </>
        )}
      </section>
      {p.earlier_open.length > 0 && (
        <section aria-labelledby="earlier-heading">
          <h3 id="earlier-heading" className="section-title">Still open from earlier retros</h3>
          <ActionTable items={p.earlier_open} caption="Actions from earlier retros that are not done" />
        </section>
      )}
    </div>
  );
}

const addDays = (day: string, n: number) => {
  const [y, m, d] = day.split("-").map(Number);
  const t = new Date(y, m - 1, d + n);
  return `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, "0")}-${String(t.getDate()).padStart(2, "0")}`;
};

/** The form that turns an idea (optionally a card) into a ticket with an owner and a date. */
export function ActionForm({
  retro, cardId, defaultTitle, count, recommended, onDone,
}: { retro: Retro; cardId: number | null; defaultTitle: string; count: number; recommended: number; onDone: () => void }) {
  const { project } = useProjectCtx();
  const members = useLoad(() => api.members(project.key), [project.key]);
  const settings = useLoad(() => api.retroSettings(project.key), [project.key]);
  const [title, setTitle] = useState(defaultTitle);
  const [assignee, setAssignee] = useState("");
  const [due, setDue] = useState("");
  const [type, setType] = useState<"task" | "bug" | "story">("task");
  const [description, setDescription] = useState("");
  const [next, setNext] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // The due date starts at the project's due-in-days setting, until the facilitator picks one.
  useEffect(() => {
    if (settings.data && due === "") setDue(addDays(todayLocal(), settings.data.action_due_days));
  }, [settings.data]); // eslint-disable-line react-hooks/exhaustive-deps

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await api.addRetroAction(retro.id, {
        title, description, type, assignee_id: Number(assignee), due_date: due, card_id: cardId, next_sprint: next,
      });
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form className="stack action-form" onSubmit={(e) => void submit(e)}>
      {count >= recommended && (
        <p className="warn" role="status">
          This retro already has {plural(count, "action")}. Teams rarely finish more than {recommended}; you can still add another.
        </p>
      )}
      <Field label="Action (what will be done)">
        <input value={title} maxLength={200} onChange={(e) => setTitle(e.target.value)} required />
      </Field>
      <div className="row">
        <Field label="Owner">
          <select value={assignee} onChange={(e) => setAssignee(e.target.value)} required>
            <option value="">Choose a person</option>
            {(members.data ?? []).map((m) => <option key={m.user.id} value={m.user.id}>{m.user.name}</option>)}
          </select>
        </Field>
        <Field label="Due">
          <input type="date" value={due} onChange={(e) => setDue(e.target.value)} required />
        </Field>
        <Field label="Type">
          <select value={type} onChange={(e) => setType(e.target.value as typeof type)}>
            <option value="task">Task</option>
            <option value="story">Story</option>
            <option value="bug">Bug</option>
          </select>
        </Field>
      </div>
      <Field label="Details (optional)">
        <textarea rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <label className="check">
        <input type="checkbox" checked={next} onChange={(e) => setNext(e.target.checked)} />
        Add it to the next planned sprint
      </label>
      <ErrorNote error={error} />
      <div className="row">
        <button type="submit" disabled={busy || title.trim() === "" || assignee === ""}>Create action</button>
      </div>
    </form>
  );
}

/** A card turned into an action from the Discuss step. */
export function CardActionDialog({ retro, cardId, cardBody, count, recommended, onClose, onDone }: {
  retro: Retro; cardId: number; cardBody: string; count: number; recommended: number; onClose: () => void; onDone: () => void;
}) {
  return (
    <Modal title="Make this an action" onClose={onClose} focusFirstField={false}>
      <p className="prose">From the card “{cardBody}”. It becomes a ticket with an owner and a due date.</p>
      <ActionForm retro={retro} cardId={cardId} defaultTitle={cardBody} count={count} recommended={recommended} onDone={() => { onDone(); onClose(); }} />
    </Modal>
  );
}

/** Step 5: the actions this retro agreed, as tickets. */
export function ActionsStep({ retro, manage, actions }: { retro: Retro; manage: boolean; actions: ActionsCtl }) {
  const [error, setError] = useState<string | null>(null);
  const open = retro.state !== "closed";
  const list = actions.data;
  if (actions.error) return <ErrorNote error={actions.error} />;
  if (!list) return <p className="muted">Loading...</p>;

  async function remove(a: RetroAction) {
    if (!window.confirm(`Remove ${a.key} from this retro? The ticket is kept.`)) return;
    try {
      await api.removeRetroAction(retro.id, a.key);
      actions.reload();
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  return (
    <div className="stack">
      <p className="prose">
        An action is a ticket with an owner and a due date, so it shows on the board and backlog and is reminded about when due.
        Agree {list.recommended} or fewer: teams rarely finish more.
      </p>
      <ErrorNote error={error} />
      {list.items.length === 0 ? (
        <p className="muted">No actions yet.</p>
      ) : (
        <>
          <p role="status">
            <strong>{plural(list.items.length, "action")}</strong>
            {list.items.length > list.recommended && <span className="warn"> That is more than the {list.recommended} a team usually finishes.</span>}
          </p>
          <ActionTable items={list.items} caption="Actions agreed in this retro" onRemove={manage && open ? (a) => void remove(a) : undefined} />
        </>
      )}
      {manage && open && (
        <section className="card" aria-labelledby="new-action-heading">
          <h3 id="new-action-heading" className="section-title">New action</h3>
          <ActionForm key={list.items.length} retro={retro} cardId={null} defaultTitle="" count={list.items.length} recommended={list.recommended} onDone={actions.reload} />
        </section>
      )}
    </div>
  );
}

export interface ActionsCtl {
  data: { items: RetroAction[]; recommended: number } | null;
  error: string | null;
  reload: () => void;
}

/** Step 6: closing the retro freezes it. */
export function CloseStep({ retro, manage, count, onClosed }: { retro: Retro; manage: boolean; count: number; onClosed: () => void }) {
  const [error, setError] = useState<string | null>(null);
  if (retro.state === "closed") {
    return (
      <p className="prose" role="status">
        This retro was closed {retro.closed_at ? fmtTime(retro.closed_at) : ""}. Its sprint data is as the team saw it, and its cards, dots, pulse, goal check, and actions can no longer change.
        The action tickets carry on as ordinary tickets.
      </p>
    );
  }
  async function close() {
    if (!window.confirm("Close this retro? Its data is frozen and nothing can be changed afterwards.")) return;
    try {
      await api.closeRetro(retro.id);
      onClosed();
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  return (
    <div className="stack">
      <p className="prose">
        Closing the retro freezes the sprint data as the team saw it, and makes the cards, dots, pulse, goal check, and action list read-only.
        The {plural(count, "action")} agreed here stay as ordinary tickets. There is no reopening.
      </p>
      {retro.state === "collecting" && <p className="muted">Reveal the cards first (in the Write step), then close.</p>}
      <ErrorNote error={error} />
      {manage ? (
        <div className="row">
          <button type="button" disabled={retro.state === "collecting"} onClick={() => void close()}>Close retro</button>
        </div>
      ) : (
        <p className="muted">The facilitator closes the retro.</p>
      )}
    </div>
  );
}
