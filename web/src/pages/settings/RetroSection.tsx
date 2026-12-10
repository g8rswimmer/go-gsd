import { useState, type FormEvent } from "react";
import { api, canConfigure } from "../../api";
import { useProjectCtx } from "../../project";
import { ErrorNote, Field, errorMessage, useLoad } from "../../ui";

/** Retro settings: how soon an action item is due, the vote budget, and the team health pulse. */
export function RetroSection() {
  const { project } = useProjectCtx();
  const cfg = useLoad(() => api.retroSettings(project.key), [project.key]);
  const editable = canConfigure(project);

  return (
    <section aria-labelledby="retro-settings-heading">
      <h2 id="retro-settings-heading">Retros</h2>
      <p className="muted">
        Action items from a retro are tickets. They are given a due date this many days out, which the team can change for
        each one; overdue ones are escalated like any overdue ticket.
      </p>
      <ErrorNote error={cfg.error} />
      {cfg.data && (
        <SettingsForm
          initial={cfg.data}
          editable={editable}
          onSave={async (patch) => {
            await api.saveRetroSettings(project.key, patch); // the form already shows what was saved
          }}
        />
      )}
    </section>
  );
}

function SettingsForm({
  initial,
  editable,
  onSave,
}: {
  initial: { action_due_days: number; dots_per_person: number; pulse_enabled: boolean };
  editable: boolean;
  onSave: (patch: { action_due_days: number; dots_per_person: number; pulse_enabled: boolean }) => Promise<void>;
}) {
  const [days, setDays] = useState(String(initial.action_due_days));
  const [dots, setDots] = useState(String(initial.dots_per_person));
  const [pulse, setPulse] = useState(initial.pulse_enabled);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setSaved(false);
    try {
      await onSave({ action_due_days: Number(days), dots_per_person: Number(dots), pulse_enabled: pulse });
      setSaved(true);
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <form className="card stack" onSubmit={submit}>
      <div className="row">
        <Field label="Action items are due in (days)">
          <input type="number" min={1} max={90} required disabled={!editable} value={days} onChange={(e) => setDays(e.target.value)} />
        </Field>
        <Field label="Votes (dots) per person in a retro">
          <input type="number" min={1} max={10} required disabled={!editable} value={dots} onChange={(e) => setDots(e.target.value)} />
        </Field>
      </div>
      <label className="check">
        <input type="checkbox" disabled={!editable} checked={pulse} onChange={(e) => setPulse(e.target.checked)} />
        Ask for a team health pulse (an anonymous 1 to 5 score)
      </label>
      <p className="muted small">Retros already started keep the number of votes they began with.</p>
      <ErrorNote error={error} />
      {editable && (
        <div className="row">
          <button type="submit">Save</button>
          {saved && <span role="status" className="ok">Saved</span>}
        </div>
      )}
    </form>
  );
}
