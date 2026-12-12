import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { api, type OrgRole, type Team, type User } from "../api";
import { useAuth } from "../auth";
import { ErrorNote, Field, ScrollRegion, errorMessage, useLoad, Pin } from "../ui";

type Panel = { user: User; kind: "edit" | "password" } | null;

/** Org administration: the people in the installation, and the teams they belong to. */
export function People() {
  const { user: me } = useAuth();
  const users = useLoad(() => api.allUsers(), []);
  const teams = useLoad(() => api.teams(), []);
  const [panel, setPanel] = useState<Panel>(null);
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);

  if (me?.role !== "admin") {
    return (
      <main>
        <h1>People</h1>
        <p className="muted">Only organization administrators can manage people and teams.</p>
      </main>
    );
  }

  async function run(action: () => Promise<unknown>, done?: string) {
    setError(null);
    setNote(null);
    try {
      await action();
      users.reload();
      teams.reload();
      if (done) setNote(done);
      return true;
    } catch (err) {
      setError(errorMessage(err));
      return false;
    }
  }

  return (
    <main className="wide">
      <Pin level="head"><h1>People</h1></Pin>
      <p className="muted">
        Everyone here can sign in and view every project. Give someone access to change a project in that project's{" "}
        <em>Settings → Access</em>. Disabling an account stops sign-in and keeps their history.
      </p>
      <ErrorNote error={error ?? users.error ?? teams.error} />
      {note && <p role="status" className="muted">{note}</p>}

      <section aria-labelledby="users-heading">
        <h2 id="users-heading">Accounts</h2>
        {users.data && (
          <ScrollRegion label="Accounts">
            <table>
              <thead>
                <tr>
                  <th>Person</th>
                  <th>Organization role</th>
                  <th>Status</th>
                  <th><span className="sr-only">Actions</span></th>
                </tr>
              </thead>
              <tbody>
                {users.data.map((u) => (
                  <tr key={u.id} className={u.disabled ? "disabled-row" : undefined}>
                    <td>{u.name} <span className="muted">{u.email}</span>{u.id === me.id && <span className="label">you</span>}</td>
                    <td>{u.role}</td>
                    <td>{u.disabled ? "Disabled" : "Active"}</td>
                    <td className="actions">
                      <button className="secondary" onClick={() => setPanel({ user: u, kind: "edit" })} aria-label={`Edit ${u.name}`}>Edit</button>
                      <button className="secondary" onClick={() => setPanel({ user: u, kind: "password" })} aria-label={`Reset password for ${u.name}`}>Reset password</button>
                      {u.disabled ? (
                        <button className="secondary" onClick={() => run(() => api.enableUser(u.id), `${u.name} can sign in again.`)} aria-label={`Enable ${u.name}`}>Enable</button>
                      ) : (
                        u.id !== me.id && (
                          <button className="secondary" onClick={() => run(() => api.disableUser(u.id), `${u.name} was signed out and can no longer sign in.`)} aria-label={`Disable ${u.name}`}>Disable</button>
                        )
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollRegion>
        )}
        {panel?.kind === "edit" && (
          <EditUser key={panel.user.id} user={panel.user} onCancel={() => setPanel(null)}
            onSave={async (patch) => {
              if (await run(() => api.updateUser(panel.user.id, patch), "Saved.")) setPanel(null);
            }} />
        )}
        {panel?.kind === "password" && (
          <ResetPassword key={panel.user.id} user={panel.user} self={panel.user.id === me.id} onCancel={() => setPanel(null)}
            onSave={async (password) => {
              const who = panel.user.name;
              if (await run(() => api.setUserPassword(panel.user.id, password), `Password set for ${who}. Tell them the new password; they were signed out.`)) setPanel(null);
            }} />
        )}
        <AddPerson onAdd={(u) => run(() => api.createUser(u), `${u.name} was added.`)} />
      </section>

      <section aria-labelledby="teams-heading">
        <h2 id="teams-heading">Teams</h2>
        <p className="muted">Teams own components and appear in report filters.</p>
        {teams.data && teams.data.length === 0 && <p className="muted">No teams yet.</p>}
        {teams.data?.map((t) => (
          <TeamCard key={t.id} team={t} people={users.data?.filter((u) => !u.disabled) ?? []} run={run} />
        ))}
        <NewTeam onAdd={(name) => run(() => api.createTeam(name), `Team ${name} was created.`)} />
      </section>
      <p className="muted">
        Each person can change their own name and password under <Link to="/account">Your account</Link>.
      </p>
    </main>
  );
}

function EditUser({ user, onSave, onCancel }: { user: User; onSave: (p: { name: string; email: string; role: OrgRole }) => void; onCancel: () => void }) {
  const [name, setName] = useState(user.name);
  const [email, setEmail] = useState(user.email);
  const [role, setRole] = useState<OrgRole>(user.role);
  return (
    <form className="row card" aria-label={`Edit ${user.name}`} onSubmit={(e) => { e.preventDefault(); onSave({ name, email, role }); }}>
      <Field label="Name"><input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required /></Field>
      <Field label="Email"><input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required /></Field>
      <Field label="Organization role">
        <select value={role} onChange={(e) => setRole(e.target.value as OrgRole)}>
          <option value="member">member</option>
          <option value="admin">admin</option>
        </select>
      </Field>
      <button type="submit">Save</button>
      <button type="button" className="secondary" onClick={onCancel}>Cancel</button>
    </form>
  );
}

function ResetPassword({ user, self, onSave, onCancel }: { user: User; self: boolean; onSave: (password: string) => void; onCancel: () => void }) {
  const [password, setPassword] = useState("");
  return (
    <form className="row card" aria-label={`Reset password for ${user.name}`} onSubmit={(e) => { e.preventDefault(); onSave(password); }}>
      <Field label={`New password for ${user.name} (at least 12 characters)`}>
        <input type="text" autoComplete="off" minLength={12} value={password} onChange={(e) => setPassword(e.target.value)} required />
      </Field>
      <button type="submit">Set password</button>
      <button type="button" className="secondary" onClick={onCancel}>Cancel</button>
      <p className="muted">{self ? "You stay signed in here." : "They are signed out everywhere and must sign in with this."}</p>
    </form>
  );
}

function AddPerson({ onAdd }: { onAdd: (u: { name: string; email: string; password: string; role: OrgRole }) => Promise<boolean> }) {
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<OrgRole>("member");
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (await onAdd({ name, email, password, role })) {
      setName("");
      setEmail("");
      setPassword("");
      setRole("member");
    }
  }
  return (
    <form className="row card" aria-label="Add a person" onSubmit={submit}>
      <Field label="Name"><input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required /></Field>
      <Field label="Email"><input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required /></Field>
      <Field label="Starting password (at least 12 characters)">
        <input type="text" autoComplete="off" minLength={12} value={password} onChange={(e) => setPassword(e.target.value)} required />
      </Field>
      <Field label="Organization role">
        <select value={role} onChange={(e) => setRole(e.target.value as OrgRole)}>
          <option value="member">member</option>
          <option value="admin">admin</option>
        </select>
      </Field>
      <button type="submit">Add person</button>
    </form>
  );
}

function TeamCard({ team, people, run }: { team: Team; people: User[]; run: (a: () => Promise<unknown>, done?: string) => Promise<boolean> }) {
  const [userId, setUserId] = useState("");
  const inTeam = new Set(team.members.map((m) => m.id));
  return (
    <div className="card team">
      <h3>{team.name}</h3>
      {team.members.length === 0 && <p className="muted">No members.</p>}
      <ul className="chips">
        {team.members.map((m) => (
          <li key={m.id}>
            {m.name}
            <button className="link" aria-label={`Remove ${m.name} from ${team.name}`} onClick={() => run(() => api.removeTeamMember(team.id, m.id))}>×</button>
          </li>
        ))}
      </ul>
      <form className="row" aria-label={`Add to ${team.name}`} onSubmit={async (e) => {
        e.preventDefault();
        if (userId && (await run(() => api.addTeamMember(team.id, Number(userId))))) setUserId("");
      }}>
        <Field label="Add a person">
          <select value={userId} onChange={(e) => setUserId(e.target.value)} required>
            <option value="">Choose...</option>
            {people.filter((u) => !inTeam.has(u.id)).map((u) => (<option key={u.id} value={u.id}>{u.name}</option>))}
          </select>
        </Field>
        <button type="submit">Add</button>
      </form>
    </div>
  );
}

function NewTeam({ onAdd }: { onAdd: (name: string) => Promise<boolean> }) {
  const [name, setName] = useState("");
  return (
    <form className="row card" aria-label="Create a team" onSubmit={async (e) => { e.preventDefault(); if (await onAdd(name)) setName(""); }}>
      <Field label="Team name"><input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required /></Field>
      <button type="submit">Create team</button>
    </form>
  );
}
