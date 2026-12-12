import type { UserRef } from "../api";

/** Who has the page open right now, from the live stream. */
export function Viewers({ people }: { people: UserRef[] }) {
  if (people.length === 0) return null;
  return (
    <p className="muted small" aria-label="Watching now">
      Here now: {people.map((v) => v.name).join(", ")}
    </p>
  );
}
