import { DECK, type GroomingRound, type VoteStats } from "../api";

/** The planning poker cards. One is pressed: the viewer's own vote. */
export function PokerDeck({
  mine,
  disabled,
  onPick,
}: {
  mine: GroomingRound["my_vote"];
  disabled: boolean;
  onPick: (card: number | "?") => void;
}) {
  const cards: (number | "?")[] = ["?", ...DECK];
  const pressed = (c: number | "?") => (c === "?" ? mine?.unsure === true : mine?.value === c);
  return (
    <div className="deck" role="group" aria-label="Your card">
      {cards.map((c) => (
        <button
          key={c}
          type="button"
          className={`card-btn${pressed(c) ? " picked" : ""}`}
          aria-pressed={pressed(c)}
          aria-label={c === "?" ? "Unsure (?)" : `${c} points`}
          disabled={disabled}
          onClick={() => onPick(c)}
        >
          {c}
        </button>
      ))}
    </div>
  );
}

const fmt = (n: number | null) => (n === null ? "-" : Number.isInteger(n) ? String(n) : n.toFixed(1));

/** The statistics of a revealed round, with a bar per card. */
export function VoteResults({ stats }: { stats: VoteStats }) {
  const counts = DECK.map((c) => [c, stats.distribution[String(c)] ?? 0] as const).filter(([, n]) => n > 0);
  const most = Math.max(1, ...counts.map(([, n]) => n));
  return (
    <div className="results">
      <dl className="stat-grid">
        <div><dt>Average</dt><dd>{fmt(stats.average)}</dd></div>
        <div><dt>Median</dt><dd>{fmt(stats.median)}</dd></div>
        <div><dt>Low</dt><dd>{fmt(stats.low)}</dd></div>
        <div><dt>High</dt><dd>{fmt(stats.high)}</dd></div>
        <div><dt>Spread</dt><dd>{fmt(stats.spread)}</dd></div>
        <div><dt>Unsure (?)</dt><dd>{stats.unsure}</dd></div>
      </dl>
      {stats.consensus && <p className="ok" role="status">Everyone agrees on {stats.low}.</p>}
      {counts.length > 0 && (
        <ul className="bars" aria-label="Votes per card">
          {counts.map(([card, n]) => (
            <li key={card}>
              <span className="bar-label">{card}</span>
              <span className="bar-track" aria-hidden="true">
                <span className="bar-fill" style={{ width: `${(n / most) * 100}%` }} />
              </span>
              <span className="bar-count">{n} {n === 1 ? "vote" : "votes"}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
