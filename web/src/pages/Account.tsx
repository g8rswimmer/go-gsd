import { useState, type FormEvent } from "react";
import { api } from "../api";
import { useAuth } from "../auth";
import { ErrorNote, Field, errorMessage, Pin } from "../ui";

/** Your own details: the name others see, and your password. */
export function Account() {
  const { user, update } = useAuth();
  const [name, setName] = useState(user?.name ?? "");
  const [nameNote, setNameNote] = useState<string | null>(null);
  const [nameError, setNameError] = useState<string | null>(null);
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [pwNote, setPwNote] = useState<string | null>(null);
  const [pwError, setPwError] = useState<string | null>(null);
  if (!user) return null;

  async function saveName(e: FormEvent) {
    e.preventDefault();
    setNameError(null);
    setNameNote(null);
    try {
      update(await api.updateMe(name));
      setNameNote("Saved.");
    } catch (err) {
      setNameError(errorMessage(err));
    }
  }

  async function savePassword(e: FormEvent) {
    e.preventDefault();
    setPwError(null);
    setPwNote(null);
    if (next !== again) {
      setPwError("The new passwords do not match.");
      return;
    }
    try {
      await api.changePassword(current, next);
      setCurrent("");
      setNext("");
      setAgain("");
      setPwNote("Password changed. You were signed out of your other sessions.");
    } catch (err) {
      setPwError(errorMessage(err));
    }
  }

  return (
    <main>
      <Pin level="head"><h1>Your account</h1></Pin>
      <p className="muted">{user.email}</p>

      <section aria-labelledby="name-heading" className="card">
        <h2 id="name-heading">Name</h2>
        <form onSubmit={saveName} className="stack">
          <Field label="Display name">
            <input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required />
          </Field>
          <div className="row">
            <button type="submit">Save name</button>
            {nameNote && <span role="status" className="muted">{nameNote}</span>}
          </div>
          <ErrorNote error={nameError} />
        </form>
      </section>

      <section aria-labelledby="pw-heading" className="card">
        <h2 id="pw-heading">Password</h2>
        <form onSubmit={savePassword} className="stack">
          <Field label="Current password">
            <input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
          </Field>
          <Field label="New password (at least 12 characters)">
            <input type="password" autoComplete="new-password" minLength={12} value={next} onChange={(e) => setNext(e.target.value)} required />
          </Field>
          <Field label="New password again">
            <input type="password" autoComplete="new-password" minLength={12} value={again} onChange={(e) => setAgain(e.target.value)} required />
          </Field>
          <div className="row">
            <button type="submit">Change password</button>
            {pwNote && <span role="status" className="muted">{pwNote}</span>}
          </div>
          <ErrorNote error={pwError} />
        </form>
      </section>
    </main>
  );
}
