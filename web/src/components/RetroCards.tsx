import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { RETRO_COLUMNS, api, type Retro, type RetroBoard, type RetroCard, type RetroColumn } from "../api";
import { ErrorNote, Modal, errorMessage } from "../ui";
import { CardActionDialog } from "./RetroActions";

const plural = (n: number, one: string) => `${n} ${n === 1 ? one : one + "s"}`;
const label = (c: RetroColumn) => RETRO_COLUMNS.find((x) => x.value === c)?.label ?? c;
const clip = (s: string, n = 48) => (s.length > n ? s.slice(0, n - 1) + "…" : s);

/** The retro's cards for the person looking, and the one way to change them: every change answers with the new board. */
export interface BoardCtl {
  board: RetroBoard | null;
  error: string | null;
  /**
   * Run a change, show the board it answers with, and report a refusal. Changes run one after
   * another, and each is given the latest board, so quick repeated clicks do not use stale numbers.
   */
  run: (change: (latest: RetroBoard | null) => Promise<RetroBoard>) => Promise<boolean>;
  reload: () => void;
  /** Fetches the board again, in line with changes this person is making, without showing an error. */
  refetch: () => Promise<void>;
}

export function useBoard(retroId: number): BoardCtl {
  const [board, setBoard] = useState<RetroBoard | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tick, setTick] = useState(0);
  const latest = useRef<RetroBoard | null>(null);
  const queue = useRef<Promise<unknown>>(Promise.resolve());

  useEffect(() => {
    let cancelled = false;
    api.retroBoard(retroId).then(
      (b) => {
        if (!cancelled) {
          latest.current = b;
          setBoard(b);
          setError(null);
        }
      },
      (e) => !cancelled && setError(errorMessage(e)),
    );
    return () => {
      cancelled = true;
    };
  }, [retroId, tick]);

  const run = useCallback((change: (latest: RetroBoard | null) => Promise<RetroBoard>) => {
    const done = queue.current.then(async () => {
      try {
        const b = await change(latest.current);
        latest.current = b;
        setBoard(b);
        setError(null);
        return true;
      } catch (e) {
        setError(errorMessage(e));
        return false;
      }
    });
    queue.current = done;
    return done;
  }, []);
  // A refetch goes through the same queue as this person's changes, so it can never land between a change and its answer.
  const refetch = useCallback(async () => {
    const done = queue.current.then(async () => {
      try {
        const b = await api.retroBoard(retroId);
        latest.current = b;
        setBoard(b);
        setError(null);
      } catch (e) {
        setError(errorMessage(e));
      }
    });
    queue.current = done;
    await done;
  }, [retroId]);
  return { board, error, run, reload: () => setTick((t) => t + 1), refetch };
}

interface StepProps {
  retro: Retro;
  ctl: BoardCtl;
  /** Contributors and up write cards, vote, and give a pulse. */
  canWrite: boolean;
  /** The facilitator: maintainers and up. */
  manage: boolean;
  /** Called when a change alters the retro itself (the reveal), so the page header follows. */
  onRetroChanged: () => void;
}

interface DiscussProps extends StepProps {
  /** Actions agreed so far, and how many are recommended, for the soft warning. */
  actionCount: number;
  recommended: number;
  /** Called after a card is turned into an action. */
  onActionAdded: () => void;
}

function RevealBar({ retro, ctl, board, onRetroChanged }: { retro: Retro; ctl: BoardCtl; board: RetroBoard; onRetroChanged: () => void }) {
  const total = Object.values(board.counts).reduce((a, b) => a + b, 0);
  async function reveal() {
    if (!window.confirm("Reveal every card to everyone? This cannot be undone.")) return;
    if (await ctl.run(() => api.revealRetro(retro.id))) onRetroChanged();
  }
  return (
    <div className="card row reveal-bar">
      <p>
        <strong>{plural(total, "card")}</strong> written so far. Reveal them when everyone has had their say: each card then shows its author, and voting opens.
      </p>
      <button onClick={() => void reveal()}>Reveal cards</button>
    </div>
  );
}

/** Step 3: write cards that nobody else can see, and give the team health pulse. */
export function WriteStep({ retro, ctl, canWrite, manage, onRetroChanged }: StepProps) {
  const { board } = ctl;
  if (!board) return <p className="muted">{ctl.error ?? "Loading..."}</p>;
  const open = board.state !== "closed";
  const collecting = board.state === "collecting";
  return (
    <div className="retro-write stack">
      <ErrorNote error={ctl.error} />
      {collecting ? (
        <p className="prose">
          Write what to keep doing, stop doing, and start doing. <strong>Nobody else can see your cards</strong> until the facilitator reveals them; you see only how many each column has.
        </p>
      ) : (
        <p className="prose">The cards are revealed (see the Discuss step). Late thoughts can still be added here.</p>
      )}
      {manage && collecting && <RevealBar retro={retro} ctl={ctl} board={board} onRetroChanged={onRetroChanged} />}
      <div className="retro-columns">
        {RETRO_COLUMNS.map((col) => (
          <WriteColumn key={col.value} retro={retro} ctl={ctl} board={board} column={col.value} canWrite={canWrite && open} />
        ))}
      </div>
      {board.pulse.enabled && <Pulse retro={retro} ctl={ctl} board={board} canWrite={canWrite && open} />}
    </div>
  );
}

function WriteColumn({ retro, ctl, board, column, canWrite }: { retro: Retro; ctl: BoardCtl; board: RetroBoard; column: RetroColumn; canWrite: boolean }) {
  const [text, setText] = useState("");
  const [editing, setEditing] = useState<number | null>(null);
  const [draft, setDraft] = useState("");
  const [repeating, setRepeating] = useState<RetroCard | null>(null);
  const mine = board.cards.filter((c) => c.column === column && c.mine);
  const heading = `heading-${column}`;
  const collecting = board.state === "collecting";

  async function add(e: FormEvent) {
    e.preventDefault();
    if (await ctl.run(() => api.addRetroCard(retro.id, column, text))) setText("");
  }
  async function save(e: FormEvent, card: RetroCard) {
    e.preventDefault();
    if (await ctl.run(() => api.editRetroCard(retro.id, card.id, draft))) setEditing(null);
  }

  return (
    <section className="card retro-column" aria-labelledby={heading}>
      <h3 id={heading} className="section-title">{label(column)}</h3>
      <p className="small muted">
        {plural(board.counts[column], "card")} written · {mine.length} yours
      </p>
      <ul className="retro-cards">
        {mine.map((c) => (
          <li key={c.id} className="retro-card">
            {editing === c.id ? (
              <form className="stack" onSubmit={(e) => void save(e, c)}>
                <textarea aria-label="Card text" rows={2} value={draft} onChange={(e) => setDraft(e.target.value)} />
                <div className="row">
                  <button type="submit">Save</button>
                  <button type="button" className="secondary" onClick={() => setEditing(null)}>Cancel</button>
                </div>
              </form>
            ) : (
              <>
                <p>{c.body}</p>
                {c.repeat_of && <RepeatNote card={c} />}
                {canWrite && (
                  <div className="row card-actions">
                    {collecting && <button type="button" className="secondary" onClick={() => { setEditing(c.id); setDraft(c.body); }}>Edit</button>}
                    {collecting && <button type="button" className="secondary" onClick={() => void ctl.run(() => api.deleteRetroCard(retro.id, c.id))}>Delete</button>}
                    <button type="button" className="secondary" onClick={() => setRepeating(c)}>Came up before</button>
                  </div>
                )}
              </>
            )}
          </li>
        ))}
      </ul>
      {canWrite && (
        <form className="stack" onSubmit={(e) => void add(e)}>
          <label className="field">
            <span className="sr-only">Add a card to {label(column)}</span>
            <textarea rows={2} maxLength={500} placeholder={`Add a card to ${label(column)}`} value={text} onChange={(e) => setText(e.target.value)} />
          </label>
          <button type="submit" disabled={text.trim() === ""}>Add card</button>
        </form>
      )}
      {repeating && <RepeatPicker retro={retro} ctl={ctl} card={repeating} onClose={() => setRepeating(null)} />}
    </section>
  );
}

function RepeatNote({ card }: { card: RetroCard }) {
  const r = card.repeat_of;
  if (!r) return null;
  return (
    <p className="small repeat-note">
      <span className="badge">Came up before</span> in {r.sprint}: “{clip(r.body, 80)}”
    </p>
  );
}

/** Choose the card of an earlier retro that this one repeats. */
function RepeatPicker({ retro, ctl, card, onClose }: { retro: Retro; ctl: BoardCtl; card: RetroCard; onClose: () => void }) {
  const [options, setOptions] = useState<{ card_id: number; body: string; sprint: string }[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    api.earlierCards(retro.id, card.column).then(setOptions, (e) => setError(errorMessage(e)));
  }, [retro.id, card.column]);

  async function choose(id: number | null) {
    if (await ctl.run(() => api.setCardRepeat(retro.id, card.id, id))) onClose();
  }
  return (
    <Modal title="Came up before" onClose={onClose} focusFirstField={false}>
      <p className="prose">Which card from an earlier retro is this the same as? “{clip(card.body, 80)}”</p>
      <ErrorNote error={error} />
      {options === null ? (
        <p className="muted">Loading...</p>
      ) : options.length === 0 ? (
        <p className="muted">No earlier retro of this project has revealed {label(card.column).toLowerCase()} cards.</p>
      ) : (
        <ul className="repeat-options">
          {options.map((o) => (
            <li key={o.card_id}>
              <button type="button" className="secondary" aria-pressed={card.repeat_of?.card_id === o.card_id} onClick={() => void choose(o.card_id)}>
                {o.sprint}: {clip(o.body, 90)}
              </button>
            </li>
          ))}
        </ul>
      )}
      <div className="row">
        {card.repeat_of && <button type="button" className="secondary" onClick={() => void choose(null)}>Not a repeat</button>}
        <button type="button" className="secondary" onClick={onClose}>Close</button>
      </div>
    </Modal>
  );
}

const PULSE_WORDS = ["Struggling", "Strained", "Okay", "Good", "Great"];

function Pulse({ retro, ctl, board, canWrite }: { retro: Retro; ctl: BoardCtl; board: RetroBoard; canWrite: boolean }) {
  const p = board.pulse;
  return (
    <section className="card" aria-labelledby="pulse-heading">
      <h3 id="pulse-heading" className="section-title">Team health pulse</h3>
      <p className="small muted">Anonymous: only the average is shown, and only once three people have answered. You see your own score.</p>
      {canWrite && (
        <fieldset className="pulse-options">
          <legend className="sr-only">How is the team doing, from 1 to 5?</legend>
          {PULSE_WORDS.map((word, i) => (
            <label key={word} className="check">
              <input
                type="radio"
                name="pulse"
                checked={p.mine === i + 1}
                onChange={() => void ctl.run(() => api.setRetroPulse(retro.id, i + 1))}
              />
              {i + 1} {word}
            </label>
          ))}
          <button type="button" className="secondary" disabled={p.mine === null} onClick={() => void ctl.run(() => api.setRetroPulse(retro.id, null))}>Clear</button>
        </fieldset>
      )}
      <p>
        {plural(p.answers, "person")} answered.{" "}
        {p.average !== null ? <>Team average <strong>{p.average.toFixed(1)}</strong> out of 5.</> : <>The average shows once {3} people have answered.</>}
      </p>
    </section>
  );
}

/** Step 4: after the reveal, group similar cards and spend dots. */
export function DiscussStep({ retro, ctl, canWrite, manage, onRetroChanged, actionCount, recommended, onActionAdded }: DiscussProps) {
  const { board } = ctl;
  if (!board) return <p className="muted">{ctl.error ?? "Loading..."}</p>;
  if (board.state === "collecting") {
    const total = Object.values(board.counts).reduce((a, b) => a + b, 0);
    return (
      <div className="stack">
        <ErrorNote error={ctl.error} />
        <p className="prose">The cards are still hidden. {plural(total, "card")} written so far; the facilitator reveals them when everyone has finished.</p>
          {manage && <RevealBar retro={retro} ctl={ctl} board={board} onRetroChanged={onRetroChanged} />}
      </div>
    );
  }
  const open = board.state === "discussing";
  return (
    <div className="retro-discuss stack">
      <ErrorNote error={ctl.error} />
      <p className="prose" role="status">
        {canWrite && open ? (
          <>You have <strong>{board.dots_left}</strong> of {board.dots_per_person} dots left. Put them on the cards the team should talk about, in any split.</>
        ) : (
          <>Each person has {board.dots_per_person} dots to spend on the cards worth discussing.</>
        )}
      </p>
      <div className="retro-columns">
        {RETRO_COLUMNS.map((col) => (
          <DiscussColumn key={col.value} retro={retro} ctl={ctl} board={board} column={col.value} canWrite={canWrite && open} manage={manage && open} actionCount={actionCount} recommended={recommended} onActionAdded={onActionAdded} />
        ))}
      </div>
    </div>
  );
}

function DiscussColumn({ retro, ctl, board, column, canWrite, manage, actionCount, recommended, onActionAdded }: {
  retro: Retro; ctl: BoardCtl; board: RetroBoard; column: RetroColumn; canWrite: boolean; manage: boolean;
  actionCount: number; recommended: number; onActionAdded: () => void;
}) {
  const [repeating, setRepeating] = useState<RetroCard | null>(null);
  const [acting, setActing] = useState<RetroCard | null>(null);
  const inColumn = board.cards.filter((c) => c.column === column);
  const heads = inColumn.filter((c) => c.merged_into === null).sort((a, b) => b.votes - a.votes || a.id - b.id);
  const members = (id: number) => inColumn.filter((c) => c.merged_into === id);
  const dots = (c: RetroCard, by: number) =>
    void ctl.run((now) => {
      const mine = now?.cards.find((k) => k.id === c.id)?.my_dots ?? c.my_dots;
      return api.setRetroDots(retro.id, c.id, Math.max(0, mine + by));
    });

  return (
    <section className="card retro-column" aria-labelledby={`discuss-${column}`}>
      <h3 id={`discuss-${column}`} className="section-title">{label(column)}</h3>
      {heads.length === 0 && <p className="muted small">No cards.</p>}
      <ul className="retro-cards">
        {heads.map((c) => (
          <li key={c.id} className="retro-card">
            <p>{c.body}</p>
            <p className="small muted">{c.author?.name}</p>
            {c.repeat_of && <RepeatNote card={c} />}
            {members(c.id).length > 0 && (
              <ul className="retro-members" aria-label="Merged cards">
                {members(c.id).map((m) => (
                  <li key={m.id}>
                    <span>{m.body}</span> <span className="small muted">{m.author?.name}</span>
                    {manage && <button type="button" className="secondary" aria-label={`Split off: ${clip(m.body)}`} onClick={() => void ctl.run(() => api.mergeRetroCard(retro.id, m.id, null))}>Split off</button>}
                  </li>
                ))}
              </ul>
            )}
            <div className="row card-actions">
              <span className="dots" aria-label={`${plural(c.votes, "dot")} in all, ${c.my_dots} yours`}>
                <strong>{c.votes}</strong> {c.votes === 1 ? "dot" : "dots"}
                {canWrite && <> · yours <strong>{c.my_dots}</strong></>}
              </span>
              {canWrite && (
                <>
                  <button type="button" className="secondary" aria-label={`Take a dot off: ${clip(c.body)}`} disabled={c.my_dots === 0} onClick={() => dots(c, -1)}>−</button>
                  <button type="button" className="secondary" aria-label={`Add a dot to: ${clip(c.body)}`} disabled={board.dots_left === 0} onClick={() => dots(c, 1)}>+</button>
                </>
              )}
            </div>
            {(canWrite || manage) && (
              <div className="row card-actions">
                {(c.mine || manage) && <button type="button" className="secondary" onClick={() => setRepeating(c)}>Came up before</button>}
                {manage && heads.length > 1 && (
                  <select
                    aria-label={`Merge into another card: ${clip(c.body)}`}
                    value=""
                    onChange={(e) => void ctl.run(() => api.mergeRetroCard(retro.id, c.id, Number(e.target.value)))}
                  >
                    <option value="">Merge into…</option>
                    {heads.filter((h) => h.id !== c.id).map((h) => <option key={h.id} value={h.id}>{clip(h.body)}</option>)}
                  </select>
                )}
                {manage && <button type="button" className="secondary" onClick={() => setActing(c)}>Make an action</button>}
                {manage && <button type="button" className="secondary" onClick={() => void ctl.run(() => api.deleteRetroCard(retro.id, c.id))}>Delete</button>}
              </div>
            )}
          </li>
        ))}
      </ul>
      {repeating && <RepeatPicker retro={retro} ctl={ctl} card={repeating} onClose={() => setRepeating(null)} />}
      {acting && (
        <CardActionDialog
          retro={retro} cardId={acting.id} cardBody={acting.body} count={actionCount} recommended={recommended}
          onClose={() => setActing(null)} onDone={onActionAdded}
        />
      )}
    </section>
  );
}
