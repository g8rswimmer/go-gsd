# 05 - Research Notes

Research date: 2026-12-06. Findings below fed requirements in [01-requirements.md](01-requirements.md) (tagged "R-" sources).

## 1. Meta GSD: what is publicly known

Meta's internal task/GSD tooling is **not publicly documented**; searches found no first-party description of it. The only public, first-party material on how Meta distributes work to engineers is the engineering post [Federation Platform and Privacy Waves](https://engineering.fb.com/2025/08/11/security/federation-platform-privacy-waves-meta-distributes-compliance-tasks/) (compliance tasks, not general feature work). Other posts ([Meta's developer workflow](https://engineering.fb.com/2023/06/27/developer-tools/meta-developer-tools-open-source/), [DrP root cause analysis](https://engineering.fb.com/2025/12/19/data-infrastructure/drp-metas-root-cause-analysis-platform-at-scale/)) cover code review and incident tooling, not tickets. A SEV is Meta's term for a critical incident.

Practices from the Privacy Waves post worth borrowing, because they address real gaps in a Jira-style tool:

| Practice (Meta) | Gap it fills | Requirement |
|-----------------|--------------|-------------|
| Tasks created programmatically from intake APIs, grouped and de-duplicated | Jira is manual-entry heavy | FR-42 |
| Ownership resolved from a catalog of assets, then auto-assigned to the owning team | Triage overhead | FR-43 |
| Shared deadlines in batches ("waves"), predictable cadence | Deadlines not first-class | FR-44, FR-45 |
| Automated reminders and escalation for overdue work, throttled to avoid noise | Notification fatigue | FR-46 |
| Auto-close when the underlying issue is fixed, reopen if closed prematurely | Stale tickets | FR-37, FR-47 |
| Guided, wizard-style steps in a task | Ticket needs context to act on | FR-48 |
| Completion rates reported at every org level; deferrals tracked | Visibility for managers | FR-49, FR-50 |
| Task-owner feedback surveys | Improving task quality | FR-51 (P2) |
| Completed tasks stored in standard format as evidence | Audit | covered by FR-9 |

**Scope decision:** Meta GSD was intended as a reference only. The Privacy Waves practices above are the extent of what is pulled in. Oncall/SEV handling, weekly planning rituals, and task-to-diff linkage are not in scope.

## 2. Jira documentation reviewed

Sources: [Generate a report](https://support.atlassian.com/jira-software-cloud/docs/generate-a-report/), [Control chart](https://support.atlassian.com/jira-software-cloud/docs/view-and-understand-the-control-chart/), [Complete a sprint](https://support.atlassian.com/jira-software-cloud/docs/complete-a-sprint/), [Manage how work flows](https://support.atlassian.com/jira-software-cloud/docs/manage-how-work-flows-in-your-team-managed-project/), [Transition a work item](https://support.atlassian.com/jira-software-cloud/docs/transition-an-issue/), [Backlog hub](https://support.atlassian.com/jira-software-cloud/docs/what-is-a-backlog/). Note: Atlassian now says "work item" and "space" where older docs say "issue" and "project"; we use "ticket" and "project".

### Reports (Jira)
- **Scrum:** Burndown, Burnup, Sprint Report, Velocity, Epic Report, Epic Burndown, Release Burndown, Version Report.
- **Kanban:** Control Chart, Cumulative Flow Diagram.
- **General:** Average Age, Created vs Resolved, Resolution Time, Pie Chart (group by field), User Workload, Time Tracking (needs time tracking).
- MVP takes: Burndown, Burnup, Sprint Report, Velocity, Control Chart, CFD, Created vs Resolved, Average Age, Resolution Time, User Workload, Epic Report. Defers: Release/Version reports (needs versions), Time Tracking, Epic Burndown.

### Definitions adopted
- **Cycle time**: time spent working on an item; time in reopened work is added. The statuses that count as "working" are user-selectable (e.g. In Progress + In Review). **Lead time** starts at creation instead.
- **Control chart**: rolling average over a window of 20% of displayed items (odd, minimum 5), with a standard deviation band; filters by status, quick filter, swimlane, time period.
- **Sprint completion**: needs Manage Sprints permission; sub-tasks must be done first; items in the board's last column are done; incomplete items go to Backlog, an existing future sprint, or a new sprint. Applies to Scrum boards only.
- **Workflow**: statuses grouped in To do / In progress / Done categories; transitions are one-way (a back-and-forth needs two); **global transitions** let any status move to a target; board columns map to one or more statuses.
- **Backlog**: ranked by drag/drop; epics panel; separate Kanban backlog view so planning items don't clutter the board; versions for release planning.

### Gaps found vs. our first draft
Added: Burnup, Sprint Report, Created vs Resolved, Average Age, Resolution Time, workload report, configurable cycle-time statuses, control-chart rolling average, global transitions, reopen handling, sprint-completion permission and rules, epic panel/report, Kanban backlog, saved filters with a small query language, versions (P2). WIP limit documentation page returned 404; WIP behavior is based on general Kanban practice (column limit with visual warning, optional hard block) and should be revisited.
