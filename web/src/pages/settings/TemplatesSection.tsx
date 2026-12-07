import { useState } from "react";
import { TICKET_TYPES, api, canConfigure, type Template, type TicketType } from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, errorMessage } from "../../ui";

export function TemplatesSection() {
  const { project, templates, reloadMeta } = useProjectCtx();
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

  return (
    <section aria-labelledby="templates-heading">
      <h2 id="templates-heading">Templates</h2>
      <p className="muted">
        A template pre-fills new tickets of a type with a description and a checklist of guided steps. The
        description is only used when the ticket is created without one.
      </p>
      <ErrorNote error={error} />
      {TICKET_TYPES.map((type) => {
        const t = templates.find((x) => x.type === type);
        return (
          <TemplateEditor
            key={`${type}-${t?.body ?? ""}-${t?.checklist.join("\n") ?? ""}`}
            type={type}
            template={t}
            editable={editable}
            onSave={(body, checklist) => run(() => api.setTemplate(project.key, type, body, checklist))}
            onDelete={() => run(() => api.deleteTemplate(project.key, type))}
          />
        );
      })}
    </section>
  );
}

function TemplateEditor({
  type,
  template,
  editable,
  onSave,
  onDelete,
}: {
  type: TicketType;
  template: Template | undefined;
  editable: boolean;
  onSave: (body: string, checklist: string[]) => void;
  onDelete: () => void;
}) {
  const [body, setBody] = useState(template?.body ?? "");
  const [steps, setSteps] = useState((template?.checklist ?? []).join("\n"));
  const dirty = body !== (template?.body ?? "") || steps !== (template?.checklist ?? []).join("\n");
  return (
    <details className="panel" open={!!template}>
      <summary>
        {type} {template ? <span className="label first">has a template</span> : <span className="muted small">no template</span>}
      </summary>
      <div className="stack panel-body">
        <Field label="Description">
          <textarea rows={4} value={body} disabled={!editable} onChange={(e) => setBody(e.target.value)} />
        </Field>
        <Field label="Checklist (one step per line)">
          <textarea rows={4} value={steps} disabled={!editable} onChange={(e) => setSteps(e.target.value)} />
        </Field>
        {editable && (
          <div className="row">
            <button
              disabled={!dirty || (!body.trim() && !steps.trim())}
              onClick={() => onSave(body, steps.split("\n").map((l) => l.trim()).filter(Boolean))}
            >
              Save {type} template
            </button>
            {template && <button className="secondary" onClick={onDelete}>Remove template</button>}
          </div>
        )}
      </div>
    </details>
  );
}
