# go-gsd Documentation

go-gsd ("Get Shit Done") is a ticket management system for developers, patterned after Meta's GSD culture and Jira. It supports both Scrum and Kanban workflows and surfaces flow metrics (velocity, cycle time, bottlenecks).

| Doc | Purpose |
|-----|---------|
| [01-requirements.md](01-requirements.md) | Vision, personas, functional and non-functional requirements, MVP scope |
| [02-architecture.md](02-architecture.md) | System architecture, data model, API, metrics design |
| [03-project-plan.md](03-project-plan.md) | Phased MVP plan, milestones, risks |
| [04-open-questions.md](04-open-questions.md) | Decisions made and questions still open |
| [05-research.md](05-research.md) | Jira and Meta research with sources, and the gaps it filled |
| [06-grooming-plan.md](06-grooming-plan.md) | Phase 7: ticket grooming (planning poker): design, milestones, decisions |
| [07-retro-plan.md](07-retro-plan.md) | Phase 8: sprint retrospective: design, milestones, decisions |
| [08-ai-plan.md](08-ai-plan.md) | Phase 9 (proposed): AI grooming assist and AI contributor |
| [install-guide.md](install-guide.md) | Installing go-gsd on one host behind HTTPS |
| [operator-guide.md](operator-guide.md) | Configuration, security, backups, upgrades, monitoring, performance, accessibility, troubleshooting |
| [api-guide.md](api-guide.md) | Using the REST API: sign-in, errors, paging, limits, webhooks (the endpoint list is [api/openapi.yaml](../api/openapi.yaml)) |
| [demos/](demos/) | Per-phase demo scripts and test checklists; [demos/release.md](demos/release.md) is the v0.1.0 end-to-end script [demos/phase-7.md](demos/phase-7.md) the grooming one, and [demos/phase-8.md](demos/phase-8.md) the retro one |
| [../CHANGELOG.md](../CHANGELOG.md) | What each release contains |

## Decisions so far

- **Interface:** Web UI + REST API
- **Deployment:** Self-hosted, single tenant, with `org_id` on all top-level tables from day one
- **Frontend:** React + TypeScript
- **Git / Slack:** GitHub only; Slack is post-MVP
- **Permissions:** everyone can view all projects; mutating requires a per-project role
- **License:** MIT
- **Database:** PostgreSQL
- **Language:** Go backend
- **MVP scope:** Auth/users/teams, Scrum (backlog, sprints), Kanban (boards, WIP limits), GitHub integration (last phase of MVP)

## Reference material

Concepts are modeled on Atlassian Jira's public documentation: ticket types and workflows, Scrum and Kanban boards, and the reports (velocity, burndown, burnup, sprint report, cumulative flow, control chart). These are not copied; we adopt the vocabulary so Jira users feel at home. Meta's internal GSD tooling is not public; see [05-research.md](05-research.md) for what could be verified.
