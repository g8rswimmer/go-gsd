import { useState, type FormEvent } from "react";
import {
  PRIORITIES,
  TICKET_TYPES,
  api,
  type Component,
  type Project,
  type Template,
  type TicketType,
  type User,
} from "../api";
import { ErrorNote, Field, errorMessage } from "../ui";

/**
 * The new-ticket form. Choosing a type fills in that type's template (a
 * description and guided checklist steps) until you edit those fields yourself.
 */
export function NewTicketForm({
  project,
  users,
  components,
  templates,
  onCancel,
  onCreated,
}: {
  project: Project;
  users: User[];
  components: Component[];
  templates: Template[];
  onCancel: () => void;
  onCreated: (key: string) => void;
}) {
  const templateFor = (type: string) => templates.find((t) => t.type === type);
  const initial = templateFor("task");

  const [title, setTitle] = useState("");
  const [type, setType] = useState<string>("task");
  const [description, setDescription] = useState(initial?.body ?? "");
  const [descriptionEdited, setDescriptionEdited] = useState(false);
  const [steps, setSteps] = useState((initial?.checklist ?? []).join("\n"));
  const [stepsEdited, setStepsEdited] = useState(false);
  const [priority, setPriority] = useState("medium");
  const [assignee, setAssignee] = useState("");
  const [component, setComponent] = useState("");
  const [points, setPoints] = useState("");
  const [due, setDue] = useState("");
  const [labels, setLabels] = useState("");
  const [parent, setParent] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  function chooseType(next: string) {
    setType(next);
    const tpl = templateFor(next);
    if (!descriptionEdited) setDescription(tpl?.body ?? "");
    if (!stepsEdited) setSteps((tpl?.checklist ?? []).join("\n"));
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const t = await api.createTicket(project.key, {
        title,
        description,
        type: type as TicketType,
        priority,
        assignee_id: assignee ? Number(assignee) : null,
        component_id: component ? Number(component) : null,
        points: points === "" ? null : Number(points),
        due_date: due || null,
        labels: labels.split(",").map((l) => l.trim()).filter(Boolean),
        parent_key: parent.trim() || null,
        // Always explicit, so clearing the steps really means "no checklist".
        checklist: steps.split("\n").map((l) => l.trim()).filter(Boolean),
      });
      onCreated(t.key);
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  }

  const tpl = templateFor(type);
  return (
    <form onSubmit={submit} className="stack">
      <Field label="Title">
        <input required maxLength={255} value={title} onChange={(e) => setTitle(e.target.value)} />
      </Field>
      <div className="row">
        <Field label="Type">
          <select value={type} onChange={(e) => chooseType(e.target.value)}>
            {TICKET_TYPES.map((t) => (<option key={t}>{t}</option>))}
          </select>
        </Field>
        <Field label="Priority">
          <select value={priority} onChange={(e) => setPriority(e.target.value)}>
            {PRIORITIES.map((p) => (<option key={p}>{p}</option>))}
          </select>
        </Field>
        <Field label="Assignee">
          <select value={assignee} onChange={(e) => setAssignee(e.target.value)}>
            <option value="">Unassigned</option>
            {users.map((u) => (<option key={u.id} value={u.id}>{u.name}</option>))}
          </select>
        </Field>
      </div>
      <Field label="Description">
        <textarea
          rows={4}
          value={description}
          onChange={(e) => {
            setDescription(e.target.value);
            setDescriptionEdited(true);
          }}
        />
      </Field>
      {(tpl || steps) && (
        <Field label={tpl ? `Checklist (one step per line; from the ${type} template)` : "Checklist (one step per line)"}>
          <textarea
            rows={3}
            value={steps}
            onChange={(e) => {
              setSteps(e.target.value);
              setStepsEdited(true);
            }}
          />
        </Field>
      )}
      <div className="row">
        <Field label="Component">
          <select value={component} onChange={(e) => setComponent(e.target.value)}>
            <option value="">None</option>
            {components.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}{c.owner_team ? ` (${c.owner_team.name})` : ""}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Due date">
          <input type="date" value={due} onChange={(e) => setDue(e.target.value)} />
        </Field>
        <Field label="Story points">
          <input type="number" min={0} max={1000} value={points} onChange={(e) => setPoints(e.target.value)} />
        </Field>
      </div>
      <div className="row">
        <Field label="Labels (comma separated)">
          <input value={labels} onChange={(e) => setLabels(e.target.value)} />
        </Field>
        <Field label={`Parent (for example ${project.key}-1)`}>
          <input value={parent} onChange={(e) => setParent(e.target.value)} />
        </Field>
      </div>
      <ErrorNote error={error} />
      <div className="row">
        <button type="submit" disabled={busy}>{busy ? "Creating..." : "Create ticket"}</button>
        <button type="button" className="secondary" onClick={onCancel}>Cancel</button>
      </div>
    </form>
  );
}
