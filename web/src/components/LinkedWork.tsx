import { api, type ExternalLink } from "../api";
import { ErrorNote, fmtTime, useLoad } from "../ui";

const KIND: Record<ExternalLink["kind"], string> = { pull_request: "Pull request", branch: "Branch", commit: "Commit" };

/** The branches, pull requests, and commits that name a ticket (FR-36). Hidden when there are none. */
export function LinkedWork({ ticketKey, refreshKey }: { ticketKey: string; refreshKey: number }) {
  const links = useLoad(() => api.links(ticketKey), [ticketKey, refreshKey]);
  if (links.error) return <ErrorNote error={links.error} />;
  if (!links.data || links.data.length === 0) return null;
  return (
    <section className="card linked-work" aria-labelledby="linked-heading">
      <h2 id="linked-heading" className="section-title">Linked work</h2>
      <ul>
        {links.data.map((l) => (
          <li key={l.id}>
            <span className="link-kind">{KIND[l.kind]}</span>
            <span className={`link-state state-${l.state}`}>{l.state}</span>
            {l.url ? (
              <a href={l.url} target="_blank" rel="noopener noreferrer">{l.title || l.external_id}</a>
            ) : (
              <span>{l.title || l.external_id}</span>
            )}
            <span className="muted small">
              {l.external_id}{l.author ? ` · ${l.author}` : ""} · {fmtTime(l.updated_at)}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
