# Phase 9: AI in go-gsd (grooming assist + AI contributor)

> Status: proposal, decisions D1-D4 and threshold/location decisions recorded below. Remaining open questions at the bottom.

## Decisions
- **D1 Pluggable providers.** `internal/ai.Provider` has an Anthropic implementation and an OpenAI-compatible implementation (configurable base URL), which covers Ollama, llama.cpp, vLLM and LM Studio. Local models are a first-class test target: `docker compose --profile local-ai` runs Ollama, and CI/integration tests use a fake provider. Chat and embedding models are configured separately (`GSD_AI_CHAT_*`, `GSD_AI_EMBED_*`) so a local embedder can pair with a hosted chat model or vice versa. The SSRF guard must allow a private base URL for the AI client only (explicit `GSD_AI_ALLOW_PRIVATE`).
- **D2 pgvector is acceptable.** Embedding dimension varies by model, so `ticket_embeddings` is keyed by `(ticket_id, model)` and re-embedded when the embed model changes. Keep a trigram/FTS fallback so similar-tickets degrades gracefully if the extension is missing.
- **D3 Contributor execution: explore MCP first** (see "Exploring the MCP recommendation"), keep an in-server agent as a later option.
- **D4 The AI votes like a participant.** Its estimate is stored as a vote by the AI bot user, hidden until reveal like everyone else's. An optional maintainer-enabled **autopilot** lets the AI groom without a meeting once it has been vetted with data (see M3b).

## Context
go-gsd is a self-hosted Go + Postgres + React tracker with planning-poker grooming (Phase 7) and retros (Phase 8). It has no LLM code today. The goal is (A) cut grooming meeting time with AI-suggested story points and similar tickets, and (B) let AI act as a real "contributor": read tickets, comment, and eventually do the work. This plan proposes Phase 9 in the repo's usual form: `docs/08-ai-plan.md`, milestones M1..M6, one PR each, a demo doc per milestone.

Findings that shape the design (from exploration):
- Search is `ILIKE` only (`internal/store/tickets.go` ~L412); no FTS, pg_trgm, or embeddings.
- Grooming accept already writes points via `Store.UpdateTicket` (`internal/store/grooming.go`), so history/webhooks work for free.
- System users exist (`users.system`, `Store.SystemUser`, `internal/store/system.go`) but have no project role and no token auth. Only per-project intake tokens (`gsdi_`) exist; `requireAuth` is cookie-only.
- The `jobs` table + worker (`internal/worker`) with `FOR UPDATE SKIP LOCKED`, and the `ticket_events` cursor fan-out used by webhooks, are the natural triggers for AI work.
- `GSD_SECRET_KEY` AES box (`internal/secrets`) can encrypt an API key. The worker has an SSRF-guarded http client (`internal/worker/client.go`).
- Every route needs `api/openapi.yaml` and an `accessRules` entry in `internal/httpapi/rbac_test.go`. Phase gate needs seed, smoke script, demo doc.

## Principles
1. **Advisory first, autonomous last.** AI suggests; humans accept. Same accept path as today.
2. **AI is an identity, not a backdoor.** It acts through the same API/permissions as a person, shows in history under its own name, and is revocable.
3. **Optional and off by default.** No `GSD_AI_*` config => feature hidden, zero behavior change. Self-hosted friendly (data leaves only to the configured provider).
4. **Auditable and bounded.** Log every call (tokens, cost, prompt version); per-org budget and rate limits.

## Part A: Grooming assist (value fastest, lowest risk)

### M1 – AI foundation
- `internal/ai`: `Provider` interface (`Complete`, `Embed`), Anthropic and OpenAI-compatible (local models) implementations, fake provider for tests (D1). Use the `claude-api` skill when implementing (structured output via tool use, prompt caching).
- Config: `GSD_AI_CHAT_PROVIDER/_MODEL/_BASE_URL`, `GSD_AI_EMBED_*`, `GSD_AI_API_KEY` (env, or stored encrypted via `internal/secrets`), `GSD_AI_MONTHLY_BUDGET`.
- Migration 00017: `ai_calls` (org, feature, model, tokens in/out, cost, ticket, latency, prompt_version), `ai_settings` (per org/project enable flags). Reversible.
- Admin endpoint to enable/disable per project and view usage. Rate limit like `limitAPI`.

### M2 – Similar tickets
- Migration 00018: enable `pgvector` extension and `ticket_embeddings(ticket_id, model, embedding, text_hash)`. Fallback if pgvector unavailable: `pg_trgm` + FTS (decide in open questions).
- Worker job `embed_ticket` triggered from `ticket_events` (created / title or description changed); backfill command `cmd/gsd embed-backfill`.
- `GET /tickets/{key}/similar?limit=` returns ticket, score, points, status, resolved time. Also usable at creation time to warn about duplicates.
- UI: "Similar tickets" panel on ticket detail and in the grooming session view.

### M3 – Point estimate suggestions
- `POST /tickets/{key}/ai/estimate` (also the engine behind the AI vote): retrieves top-k similar *completed* tickets with their points and actual cycle time (from existing metrics), plus the team's recent velocity, and asks the model for `{points (from deck ?,1,2,3,5,8,13), confidence, rationale, comparable_keys, missing_info[]}`. Validate against the deck server-side.
- Grooming integration (`internal/store/grooming.go`, `internal/httpapi/grooming.go`): the AI casts a normal vote as the AI bot user (D4), hidden until reveal, with rationale and comparables attached to the vote and shown on reveal. No special "before vote" mode. Accept flow unchanged. Record AI vote vs final points to measure accuracy.
- Pre-groom batch: `POST /grooming-sessions/{id}/ai/prepare` runs estimate + similar + "needs clarification" flags for the whole queue so the meeting starts with data; tickets with high confidence and small spread can be fast-tracked.

### M3b – AI autopilot grooming (maintainer opt-in)
Goal: after the AI is vetted with enough data, let it groom tickets without a meeting.
- **Gate to enable:** new permission `PermAIAutopilot` held by project `maintainer` and above (and org admin) only. Enabling is an explicit, audited action; disabling is one click (kill switch), also available to `project_admin`.
- **Vetting data, shown on the settings page before the toggle works:** over the last N revealed grooming votes (default 50, min 20 sessions-tickets), the AI's vote vs the accepted points: exact-match %, within-one-deck-step %, bias (over/under-estimate), and calibration of its confidence. Autopilot cannot be enabled until configured thresholds are met (defaults: within-one-step >= 85%, exact >= 50%); maintainer can raise but not lower below a floor set by org admin.
- **Shadow mode first:** AI votes on tickets entering the backlog/queue but changes nothing; stats accumulate.
- **Autopilot behavior:** for tickets in a configured trigger state (e.g. `ready for grooming`), the AI runs the estimate. If confidence >= threshold and the ticket passes the quality check (M4), it writes points via `Store.UpdateTicket` as the AI bot user with a comment containing the rationale and comparables. Otherwise it leaves the ticket for human grooming with its questions as a comment.
- **Safety:** daily cap on auto-accepted tickets, never touches tickets with existing points unless asked, humans can override at any time and overrides feed back into the agreement stats. Auto-disable if rolling agreement drops below the floor. Everything appears in ticket history under the AI user.

### M4 – Grooming quality assistant
- Per ticket: draft acceptance criteria, flag vague/oversized tickets and suggest splits, list questions to ask. Output as a suggestion the user can paste into description/comment (never auto-applied).
- Metrics: AI-vs-final-point agreement, meeting time per ticket before/after, in `internal/metrics` and the existing grooming stats.

## Part B: AI as a contributor

### M5 – Bot identity + comment-only contributor
- Migration 00019: `bot_accounts` (user_id -> system user, project role, scopes, enabled) and `api_tokens` (`gsdb_` prefix, hashed, per bot, expiry, last used). Extend `requireAuth` to accept `Authorization: Bearer` mapped to the bot user; project role grants permissions via `internal/auth/permission.go`. Start with role `contributor` and scope `read + comment`. Add `SystemAI`/named bot kinds so history shows "AI" (or the bot's name); keep them out of assignee pickers unless explicitly allowed.
- Triggers: worker consumes `ticket_events` (assigned to bot, `@bot` mention in comment, label `ai-review`) and enqueues an `ai_review` job. The bot reads the ticket, comments, and parent epic, then posts a comment (clarifying questions, duplicate links, risks, estimate rationale). Loop guards: never respond to own comments, max N comments per ticket, per-project kill switch.
- Admin UI: create bot, choose project/role, mint/revoke token, see activity and spend.
- **Recommended path (see below):** expose go-gsd as an **MCP server** (`cmd/gsd mcp`, tools: search_tickets, get_ticket, add_comment, transition, list_similar) so external agents (Claude Code, etc.) work as contributors using the bot token. Recommended because it avoids building an agent loop inside the server.

#### Exploring the MCP recommendation
Why: the server stays small (no agent loop, sandbox, or repo credentials), and any MCP-capable agent can be a contributor, including one backed by a local model, which fits D1.
- Transport: Streamable HTTP endpoint on the same binary (`/mcp`, bearer `gsdb_` token) plus an optional `gsd mcp` stdio subcommand for local use. Tools are thin wrappers over existing store methods, so RBAC, history and rate limits are unchanged.
- Initial tools: `search_tickets`, `get_ticket`, `list_similar`, `list_comments`, `add_comment`, `get_grooming_queue`, `cast_vote`, `transition_ticket` (gated by scope), `link_pull_request`. Resources: ticket, project workflow, definition-of-done text.
- Scopes on the token (`read`, `comment`, `vote`, `transition`, `edit`) so the same bot can be read-only at first.
- Spike (first task of M5, 1-2 days): run Claude Code / an Agent SDK script against a seeded demo instance via MCP and a local Ollama-backed MCP client, to judge tool ergonomics and prompt-injection exposure before committing to the tool list.
- Trade-off: external agents need hosting and scheduling (cron, GitHub Action, or webhook trigger from go-gsd). The in-server worker path (job + provider) remains for simple comment-only reviews that need no tools beyond reading the ticket.

### M6 – Working on tickets (agent execution) + release
- Needs what does not exist yet: project repo URL/default branch (`projects` columns), a GitHub outbound client and credentials (`internal/integration`), and an execution environment. Recommended design: **go-gsd does not run code itself.** It dispatches a "work request" (webhook/MCP/queue) to an external runner (e.g. Claude Code via GitHub Action or a Claude Agent SDK worker) which clones, branches `ABC-123-...`, implements, opens a PR, and comments on the ticket. The existing GitHub webhook rules (`project_github_rules`, `ticket_external_links`) then move the ticket automatically on PR open/merge, and the PR is reviewed by a human.
- Guardrails: opt-in per ticket (`ai-work` label or assign to bot), only tickets with accepted points/criteria and below a size threshold, PR-only (never push to main), human review required, budget cap, full audit in history.
- M6 also carries the usual: seed data, smoke script, `docs/demos/phase-9*.md`, CHANGELOG, `demo-phase-9` tag.

## Critical files
- New: `internal/ai/*`, `internal/store/{ai,embeddings,bots}.go`, `internal/httpapi/ai.go`, `internal/domain/ai.go`, `internal/worker` jobs, `web/src/pages` panels, migrations 00017+, `docs/08-ai-plan.md`.
- Modified: `internal/config/config.go`, `.env.example`, `internal/httpapi/{server,middleware}.go`, `internal/auth/permission.go`, `internal/store/{system,grooming}.go`, `api/openapi.yaml`, `internal/httpapi/rbac_test.go`, `web/src/api.ts`.

## Risks
- Estimate quality / anchoring bias: reveal-after-vote default, track agreement, show rationale and comparables.
- Data privacy: ticket text goes to provider; off by default, per-project opt-in, document in operator guide.
- Cost / runaway loops: budgets, per-ticket comment caps, bot-comment ignore rule.
- Prompt injection from ticket text/intake API/GitHub: treat ticket content as untrusted data, bot has least-privilege scopes, no tool that can exfiltrate or escalate.
- pgvector availability on user Postgres: provide FTS/trigram fallback.

## Verification
- Unit: domain validation (deck), prompt builders, provider fake; table-driven tests.
- Integration (`GSD_TEST_DATABASE_URL`, `newEnv`/`client` harness): similar-tickets ranking, estimate endpoint with fake provider, grooming accept with AI suggestion, bot token auth and RBAC (bot cannot exceed role), loop guard, budget cutoff. `TestRoutesAreClassified` and OpenAPI test pass.
- `make ci`, `make test-integration`, `make demo-smoke`; demo script per milestone; manual run with a real key on seeded data to compare AI vs historical points.

## Local model targets (for D1 testing)
Model names move quickly; verify tags with `ollama list` / the Ollama library before pinning, and pin exact tags in the compose profile and docs. The selection criteria matter more than the names:
- **Chat/estimate model:** must support JSON-schema constrained output (Ollama `format`) and tool calling (needed for the MCP agent). Start with a ~8B-14B instruct model that fits in 16 GB of RAM/VRAM, and a ~20B-30B tier for quality comparison.
  - Primary candidates: `qwen3:8b` (default dev model), `qwen3:14b`, `gpt-oss:20b`, `llama3.1:8b` as a baseline.
  - Compare each against the hosted Anthropic model on the same seeded tickets: agreement with historical points, JSON validity rate, latency.
- **Embedding model:** small, fast, multilingual-tolerant. Candidates: `nomic-embed-text` (768-d, default dev), `mxbai-embed-large` (1024-d), `bge-m3` (1024-d, multilingual). Dimension differs per model, which is why embeddings are keyed by model (D2).
- **Eval harness (M1/M3):** `cmd/gsd ai-eval` replays closed tickets with known points through a configured provider and prints exact/within-one agreement, bias, JSON failure rate and latency, so model choice is data-driven and the same numbers feed the autopilot vetting (M3b).
- Small local models will be weaker at estimation; expect them to be useful for similar-ticket embeddings and draft comments, with estimates treated as just another vote. Autopilot thresholds are what protect against a weak model.

## Decisions on thresholds and location
- Autopilot starting thresholds accepted: within-one-deck-step >= 85%, exact >= 50%, minimum 50 votes (org admin can set a stricter floor).
- The external contributor runner lives **in this repo** as `cmd/gsd-agent`. It is a separate binary from `cmd/gsd`: it speaks MCP to a go-gsd instance with a bot token, uses the configured `ai.Provider` for the model, and (M6) clones the repo, works on a branch and opens a PR. Keeping it a separate binary keeps the server free of repo credentials and code execution. It shares `internal/ai`.

## Open questions
1. Hardware available for local model testing (RAM/VRAM)? This decides whether the 14B-30B tier is practical.
2. For M6, which git host credentials should `gsd-agent` use (GitHub App vs fine-grained PAT)? Decide after the MCP spike.
