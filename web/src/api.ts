export type OrgRole = "admin" | "member";
export type ProjectRole = "contributor" | "maintainer" | "project_admin";
export type TicketType = "epic" | "story" | "task" | "bug" | "sub-task";
export type Priority = "lowest" | "low" | "medium" | "high" | "highest";
export type Category = "todo" | "in_progress" | "done";

export const TICKET_TYPES: TicketType[] = ["epic", "story", "task", "bug", "sub-task"];
export const PRIORITIES: Priority[] = ["lowest", "low", "medium", "high", "highest"];
export const CATEGORIES: { value: Category; label: string }[] = [
  { value: "todo", label: "To do" },
  { value: "in_progress", label: "In progress" },
  { value: "done", label: "Done" },
];

export interface User {
  id: number;
  email: string;
  name: string;
  role: OrgRole;
  disabled?: boolean;
}
export interface UserRef {
  id: number;
  name: string;
}
export interface Team {
  id: number;
  name: string;
  members: UserRef[];
}
export interface Project {
  id: number;
  key: string;
  name: string;
  team_id: number | null;
  your_role: ProjectRole | "admin" | "viewer";
}
export interface Status {
  id: number;
  name: string;
  category: Category;
  position: number;
  is_global_target: boolean;
}
export interface Transition {
  from_status_id: number;
  to_status_id: number;
}
export interface Workflow {
  statuses: Status[];
  transitions: Transition[];
}
export interface StatusRef {
  id: number;
  name: string;
  category: Category;
}
export interface ChecklistItem {
  id: number;
  text: string;
  done: boolean;
}
export interface Ticket {
  id: number;
  key: string;
  project_key: string;
  number: number;
  type: TicketType;
  title: string;
  description: string;
  priority: Priority;
  status: StatusRef;
  assignee: UserRef | null;
  reporter: UserRef;
  parent_key: string | null;
  points: number | null;
  labels: string[];
  due_date: string | null;
  component: { id: number; name: string } | null;
  team: { id: number; name: string } | null;
  checklist: ChecklistItem[];
  rank: number;
  sprint: SprintRef | null;
  scope_change: TicketScope | null;
  status_since: string;
  created_at: string;
  updated_at: string;
  resolved_at: string | null;
}
export interface SprintRef {
  id: number;
  name: string;
  state: "planned" | "active" | "closed";
}
export interface TicketScope {
  kind: "added" | "repointed";
  from: number | null;
}
export interface ScopeChange {
  added_count: number;
  added_points: number;
  removed_count: number;
  removed_points: number;
  changed_count: number;
  changed_delta: number;
}
export interface Sprint {
  id: number;
  name: string;
  goal: string;
  state: "planned" | "active" | "closed";
  starts_on: string | null;
  ends_on: string | null;
  started_at: string | null;
  completed_at: string | null;
  ticket_count: number;
  points: number;
  done_count: number;
  done_points: number;
  committed_count: number | null;
  committed_points: number | null;
  completed_count: number | null;
  completed_points: number | null;
  scope: ScopeChange;
  scope_changed: boolean;
}
export interface SprintPlan {
  sprint: Sprint;
  tickets: Ticket[];
  total: number;
}
export interface PlanningView {
  sprints: SprintPlan[];
  backlog: { tickets: Ticket[]; total: number; points: number; next_cursor: number | null };
}
export interface EpicProgress {
  key: string;
  title: string;
  status: StatusRef;
  total_count: number;
  done_count: number;
  total_points: number;
  done_points: number;
  remaining_points: number;
  unestimated_count: number;
}
export type CompleteDestination =
  | { destination: "backlog" }
  | { destination: "sprint"; sprint_id: number }
  | { destination: "new_sprint"; new_sprint: { name: string; goal?: string; starts_on?: string; ends_on?: string } };

export interface Comment {
  id: number;
  author: UserRef;
  body: string;
  created_at: string;
}
export interface HistoryEvent {
  id: number;
  actor: UserRef;
  type: "created" | "field_changed" | "status_changed" | "comment_added" | "scope_changed" | "linked";
  sprint_id?: number;
  field?: string;
  old_value?: string;
  new_value?: string;
  from_status?: StatusRef;
  to_status?: StatusRef;
  at: string;
}
export interface Member {
  user: UserRef;
  email: string;
  role: ProjectRole;
}
export interface TicketList {
  items: Ticket[];
  next_cursor: number | null;
}
export interface Component {
  id: number;
  name: string;
  owner_team: { id: number; name: string } | null;
}
export interface Template {
  type: TicketType;
  body: string;
  checklist: string[];
}
export interface SavedFilter {
  id: number;
  name: string;
  shared: boolean;
  mine: boolean;
  owner: UserRef;
  params: Record<string, string>;
}
export interface BoardColumn {
  id: number;
  name: string;
  position: number;
  wip_limit: number | null;
  status_ids: number[];
}
export interface Board {
  id: number;
  project_key: string;
  name: string;
  type: "kanban" | "scrum";
  /** Statuses whose first entry starts the cycle-time clock; empty means every in-progress status. */
  cycle_time_status_ids: number[];
  columns: BoardColumn[];
}
export interface BoardColumnView extends BoardColumn {
  wip_count: number;
  wip_exceeded: boolean;
  total: number;
  tickets: Ticket[];
}
export interface BoardView {
  board: Board;
  columns: BoardColumnView[];
  backlog_count: number;
  /** The active sprint of a scrum board's project; null on a kanban board or when none is running. */
  sprint: Sprint | null;
}
export interface ColumnInput {
  id?: number;
  name: string;
  wip_limit: number | null;
  status_ids: number[];
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}


// ---- reports ----

export interface ReportRange {
  from: string;
  to: string;
  projects: string[] | null;
}
export interface Summary {
  count: number;
  mean: number;
  median: number;
  p85: number;
  min: number;
  max: number;
  std_dev: number;
}
export interface Sample {
  key: string;
  title: string;
  type: string;
  resolved_at: string;
  days: number;
  average: number;
  lower: number;
  upper: number;
}
export interface Distribution {
  range: ReportRange;
  samples: Sample[];
  summary: Summary;
  window: number;
  excluded: number;
  cycle_time_statuses?: string[];
}
export interface ThroughputBucket {
  start: string;
  end: string;
  count: number;
  points: number;
}
export interface FlowBucket {
  start: string;
  end: string;
  created: number;
  resolved: number;
  diff: number;
  cumulative: number;
}
export interface StatusTime {
  status: string;
  category: Category;
  visits: number;
  total_days: number;
  avg_days: number;
  bottleneck: boolean;
}
export interface TimeInStatus {
  range: ReportRange;
  min_visits: number;
  bottleneck: string | null;
  statuses: StatusTime[];
}
export interface Cfd {
  range: ReportRange;
  dates: string[];
  series: { status: string; category: Category; counts: number[] }[];
}
export interface AgeReport {
  count: number;
  mean_days: number;
  median_days: number;
  by_status: { status: string; count: number; avg_days: number; max_days: number }[];
  oldest: { key: string; title: string; status: string; days: number }[];
}
export interface WorkloadRow {
  assignee_id: number | null;
  name: string;
  open: number;
  in_progress: number;
  open_points: number;
  unestimated: number;
}
export interface CompletionRow {
  group: string;
  due: number;
  on_time: number;
  late: number;
  overdue: number;
  upcoming: number;
  rate: number | null;
  deferrals: number;
}
export interface Deferral {
  key: string;
  title: string;
  field: "due_date" | "sprint";
  from: string;
  to: string;
  at: string;
  actor: string;
}
export interface VelocityRow {
  sprint_id: number;
  name: string;
  starts_on: string | null;
  ends_on: string | null;
  completed_at: string;
  committed_points: number;
  completed_points: number;
  committed_count: number;
  completed_count: number;
  trailing_average: number;
}
export interface SprintDay {
  date: string;
  scope: number;
  completed: number;
  remaining: number;
  ideal: number | null;
}
export interface SprintReportTicket {
  key: string;
  title: string;
  type: string;
  status: string;
  points: number | null;
  committed: boolean;
}
export interface SprintReport {
  sprint: Sprint;
  completed: SprintReportTicket[];
  pushed_back: SprintReportTicket[];
  added: SprintReportTicket[];
  removed: SprintReportTicket[];
  completed_points: number;
  pushed_back_points: number;
  added_points: number;
  removed_points: number;
}
export interface EpicReport extends EpicProgress {
  children: { key: string; title: string; type: string; status: StatusRef; points: number | null; done: boolean; assignee: string; sprint: string }[];
  by_status: { status: string; count: number; points: number }[];
}

/** The filter every report shares (FR-35). */
export interface ReportFilter {
  from: string;
  to: string;
  projects: string[];
  team: string;
  types: string[];
}

export function reportQuery(f: ReportFilter, extra: Record<string, string> = {}): string {
  const q = new URLSearchParams();
  if (f.from) q.set("from", f.from);
  if (f.to) q.set("to", f.to);
  for (const p of f.projects) q.append("project", p);
  if (f.team) q.set("team", f.team);
  for (const t of f.types) q.append("type", t);
  for (const [k, v] of Object.entries(extra)) q.set(k, v);
  return q.toString();
}

// ---- integrations and notifications ----

export interface ExternalLink {
  id: number;
  kind: "pull_request" | "branch" | "commit";
  external_id: string;
  repo: string;
  title: string;
  url: string;
  state: "open" | "draft" | "merged" | "closed" | "active" | "deleted";
  author: string;
  created_at: string;
  updated_at: string;
}
export interface GitHubRules {
  configured: boolean;
  on_opened_status_id: number | null;
  on_merged_status_id: number | null;
  close_when_all_merged: boolean;
  reopen_on_new_pr: boolean;
}
export interface GitHubRulesResponse {
  rules: GitHubRules;
  webhook_ready: boolean;
}
export interface WebhookEndpoint {
  id: number;
  url: string;
  events: string[];
  active: boolean;
  created_at: string;
  secret?: string;
}
export interface WebhookDelivery {
  id: number;
  event: string;
  status: "pending" | "delivered" | "failed";
  attempts: number;
  response_code: number | null;
  error?: string;
  created_at: string;
  delivered_at: string | null;
}
export interface IntakeToken {
  id: number;
  name: string;
  created_at: string;
  last_used_at: string | null;
  token?: string;
}
export interface DueItem {
  key: string;
  title: string;
  due_date: string;
  days_overdue?: number;
  assignee?: string;
}
export interface Notification {
  id: number;
  type: "assigned" | "mentioned" | "commented" | "reminder" | "escalation";
  ticket: { key: string; title: string } | null;
  actor: UserRef | null;
  data: { excerpt?: string; due?: DueItem[]; overdue?: DueItem[]; tickets?: DueItem[] };
  read_at: string | null;
  created_at: string;
}
export interface NotificationPage {
  items: Notification[];
  unread: number;
  next_cursor?: number;
}
export interface ReminderResult {
  reminders: number;
  tickets: number;
  escalations: number;
  escalated: number;
}

export type QueueState = "pending" | "voting" | "revealed" | "accepted" | "skipped";
/** The planning poker deck, in order; "?" (no estimate) is sent as unsure, not a number. */
export const DECK = [1, 2, 3, 5, 8, 13];
export interface GroomingSession {
  id: number;
  name: string;
  state: "planned" | "active" | "closed";
  facilitator: UserRef;
  version: number;
  ticket_count: number;
  accepted_count: number;
  skipped_count: number;
  accepted_points: number;
  created_at: string;
  started_at: string | null;
  closed_at: string | null;
}
export interface GroomingTicket {
  key: string;
  title: string;
  type: TicketType;
  description: string;
  points: number | null;
  state: QueueState;
  position: number;
  round: number;
  final_points: number | null;
}
export interface GroomingVote {
  user: UserRef;
  value?: number;
  unsure?: boolean;
}
export interface VoteStats {
  count: number;
  unsure: number;
  average: number | null;
  median: number | null;
  low: number | null;
  high: number | null;
  spread: number | null;
  consensus: boolean;
  suggested: number | null;
  distribution: Record<string, number>;
}
export interface GroomingRound {
  ticket_key: string;
  round: number;
  state: "voting" | "revealed";
  votes: GroomingVote[];
  my_vote: GroomingVote | null;
  stats: VoteStats | null;
}
export interface GroomingDetail extends GroomingSession {
  tickets: GroomingTicket[];
  current: GroomingRound | null;
  viewers: UserRef[];
}

export type GoalResult = "met" | "partly" | "not";
export const GOAL_RESULTS: { value: GoalResult; label: string }[] = [
  { value: "met", label: "Met" },
  { value: "partly", label: "Partly met" },
  { value: "not", label: "Not met" },
];
export interface Retro {
  id: number;
  sprint: Sprint;
  state: "collecting" | "discussing" | "closed";
  facilitator: UserRef;
  version: number;
  dots_per_person: number;
  goal_result: GoalResult | null;
  goal_note: string;
  created_at: string;
  revealed_at: string | null;
  closed_at: string | null;
}
export type RetroColumn = "keep" | "stop" | "start";
export const RETRO_COLUMNS: { value: RetroColumn; label: string }[] = [
  { value: "keep", label: "Keep doing" },
  { value: "stop", label: "Stop doing" },
  { value: "start", label: "Start doing" },
];
export interface RetroRepeat {
  card_id: number;
  body: string;
  sprint: string;
}
export interface RetroCard {
  id: number;
  column: RetroColumn;
  body: string;
  /** Null until the reveal, except on your own cards. */
  author: UserRef | null;
  mine: boolean;
  merged_into: number | null;
  repeat_of: RetroRepeat | null;
  votes: number;
  my_dots: number;
  created_at: string;
}
export interface RetroPulse {
  enabled: boolean;
  answers: number;
  /** Present once three people have answered. */
  average: number | null;
  mine: number | null;
}
export interface RetroBoard {
  state: Retro["state"];
  dots_per_person: number;
  dots_left: number;
  counts: Record<RetroColumn, number>;
  cards: RetroCard[];
  pulse: RetroPulse;
  /** People connected to the live stream right now. */
  viewers: UserRef[];
}
export type ActionState = "done" | "done_late" | "open" | "overdue";
export interface RetroAction {
  key: string;
  title: string;
  assignee: UserRef | null;
  status: StatusRef;
  due_date: string | null;
  resolved_at: string | null;
  state: ActionState;
  sprint: string | null;
  from_card: string | null;
  retro_id: number;
  retro_sprint: string;
  created_at: string;
}
export interface RetroActions {
  items: RetroAction[];
  recommended: number;
}
export interface ActionTally {
  total: number;
  done: number;
  done_late: number;
  open: number;
  overdue: number;
}
export interface RetroTrendRow {
  retro_id: number;
  sprint: string;
  state: Retro["state"];
  goal_result: GoalResult | null;
  actions: ActionTally;
  pulse: number | null;
  pulse_answers: number;
  say_do: number | null;
  carry_over: number | null;
}
export interface RecurringTheme {
  text: string;
  column: RetroColumn;
  retros: number;
  sprints: string[];
}
export interface RetroTrends {
  retros: RetroTrendRow[];
  follow_through: ActionTally;
  themes: RecurringTheme[];
}
export interface PreviousActions {
  retro: { id: number; sprint: string; state: Retro["state"] } | null;
  items: RetroAction[];
  earlier_open: RetroAction[];
}
export interface NewRetroAction {
  title: string;
  description: string;
  type: "task" | "bug" | "story";
  assignee_id: number;
  due_date: string;
  card_id: number | null;
  next_sprint: boolean;
}
export interface Amount {
  count: number;
  points: number;
}
export interface Ratio {
  points: number | null;
  count: number | null;
}
export interface RetroTicket {
  key: string;
  title: string;
  type: string;
  status: string;
  status_category: Category;
  assignee: string;
  points: number | null;
  group: "committed" | "added" | "removed";
  completed: boolean;
  added_at: string | null;
  removed_at: string | null;
  days_in_status: number | null;
  carried: number;
  destination: string;
}
export interface RetroLane {
  status: string;
  category: Category;
  visits: number;
  total_days: number;
  avg_days: number;
  bottleneck: boolean;
  share: number;
}
export interface RetroPerson {
  assignee_id: number | null;
  name: string;
  done_count: number;
  done_points: number;
  open_count: number;
  open_points: number;
  unestimated: number;
}
export interface RetroTrendRow {
  sprint_id: number;
  name: string;
  say_do: number | null;
  carry_over: number | null;
  scope_added: number | null;
  velocity: number;
}
export interface RetroData {
  sprint: Sprint;
  frozen: boolean;
  generated_at: string;
  figures: Record<"committed" | "delivered_committed" | "added" | "removed" | "completed" | "not_completed", Amount>;
  say_do: Ratio;
  carry_over: Ratio;
  scope_added: Ratio;
  scope: {
    added: Amount;
    removed: Amount;
    net_reestimate: number;
    added_percent: number | null;
    timeline: { date: string; added: number; added_points: number; removed: number; removed_points: number }[];
  };
  velocity: { completed: number; trailing_average: number; sprints: number };
  tickets: RetroTicket[];
  unestimated: string[];
  progress: { committed: number; days: SprintDay[] };
  lanes: RetroLane[];
  cycle: {
    summary: { count: number; mean: number; median: number; p85: number; min: number; max: number };
    slowest: { key: string; title: string; type: string; days: number }[];
    excluded: number;
  };
  flow: { dates: string[]; series: { status: string; category: Category; counts: number[] }[] };
  workload: RetroPerson[];
  mix: { done: { type: string; count: number; points: number }[]; bugs_created: number; bugs_done: number };
  trend: RetroTrendRow[];
}
export interface RetroSettings {
  action_due_days: number;
  dots_per_person: number;
  pulse_enabled: boolean;
}

let onUnauthorized: () => void = () => {};
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  headers: Record<string, string> = {},
): Promise<{ data: T; etag: string | null }> {
  const res = await fetch("/api/v1" + path, {
    method,
    credentials: "same-origin",
    headers: { ...(body !== undefined ? { "Content-Type": "application/json" } : {}), ...headers },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    let detail = res.statusText;
    try {
      detail = ((await res.json()) as { detail?: string }).detail ?? detail;
    } catch {
      // non-JSON error body: keep the status text
    }
    if (res.status === 401 && path !== "/auth/login") onUnauthorized();
    throw new ApiError(res.status, detail);
  }
  const data = res.status === 204 ? (undefined as T) : ((await res.json()) as T);
  return { data, etag: res.headers.get("ETag") };
}

const get = <T>(path: string) => request<T>("GET", path).then((r) => r.data);
const send = <T>(method: string, path: string, body?: unknown) => request<T>(method, path, body).then((r) => r.data);
const items = <T>(path: string) => get<{ items: T[] }>(path).then((r) => r.items);

export const api = {
  login: (email: string, password: string) => send<User>("POST", "/auth/login", { email, password }),
  logout: () => send<void>("POST", "/auth/logout"),
  me: () => get<User>("/me"),
  users: () => items<User>("/users"),
  allUsers: () => items<User>("/users?include_disabled=true"),
  createUser: (u: { email: string; name: string; password: string; role: OrgRole }) => send<User>("POST", "/users", u),
  updateUser: (id: number, patch: { name?: string; email?: string; role?: OrgRole }) =>
    send<User>("PATCH", `/users/${id}`, patch),
  setUserPassword: (id: number, password: string) => send<void>("PUT", `/users/${id}/password`, { password }),
  disableUser: (id: number) => send<User>("POST", `/users/${id}/disable`),
  enableUser: (id: number) => send<User>("POST", `/users/${id}/enable`),
  updateMe: (name: string) => send<User>("PATCH", "/me", { name }),
  changePassword: (current_password: string, new_password: string) =>
    send<void>("PUT", "/me/password", { current_password, new_password }),
  createTeam: (name: string) => send<Team>("POST", "/teams", { name }),
  addTeamMember: (teamId: number, userId: number) => send<void>("POST", `/teams/${teamId}/members`, { user_id: userId }),
  removeTeamMember: (teamId: number, userId: number) => send<void>("DELETE", `/teams/${teamId}/members/${userId}`),
  teams: () => items<Team>("/teams"),

  projects: () => items<Project>("/projects"),
  project: (key: string) => get<Project>(`/projects/${key}`),
  createProject: (key: string, name: string, method: "kanban" | "scrum" = "kanban") =>
    send<Project>("POST", "/projects", { key, name, method }),
  members: (key: string) => items<Member>(`/projects/${key}/members`),
  setMember: (key: string, userId: number, role: ProjectRole) =>
    send<void>("PUT", `/projects/${key}/members/${userId}`, { role }),
  removeMember: (key: string, userId: number) => send<void>("DELETE", `/projects/${key}/members/${userId}`),

  workflow: (key: string) => get<Workflow>(`/projects/${key}/workflow`),
  addStatus: (key: string, name: string, category: Category, isGlobalTarget: boolean) =>
    send<Status>("POST", `/projects/${key}/workflow/statuses`, { name, category, is_global_target: isGlobalTarget }),
  updateStatus: (key: string, id: number, patch: { name?: string; category?: Category; is_global_target?: boolean }) =>
    send<Status>("PATCH", `/projects/${key}/workflow/statuses/${id}`, patch),
  deleteStatus: (key: string, id: number) => send<void>("DELETE", `/projects/${key}/workflow/statuses/${id}`),
  reorderStatuses: (key: string, ids: number[]) => send<void>("PUT", `/projects/${key}/workflow/order`, { status_ids: ids }),
  setTransitions: (key: string, transitions: Transition[]) =>
    send<void>("PUT", `/projects/${key}/workflow/transitions`, { transitions }),

  boards: (key: string) => items<Board>(`/projects/${key}/boards`),
  createBoard: (key: string, name: string, type: "kanban" | "scrum" = "kanban") =>
    send<Board>("POST", `/projects/${key}/boards`, { name, type }),
  renameBoard: (id: number, name: string) => send<Board>("PATCH", `/boards/${id}`, { name }),
  deleteBoard: (id: number) => send<void>("DELETE", `/boards/${id}`),
  setColumns: (id: number, columns: ColumnInput[]) => send<Board>("PUT", `/boards/${id}/columns`, { columns }),
  boardView: (id: number, query: URLSearchParams) => get<BoardView>(`/boards/${id}/view?${query.toString()}`),
  planning: (id: number, query: URLSearchParams) => get<PlanningView>(`/boards/${id}/planning?${query.toString()}`),
  sprints: (key: string) => items<Sprint>(`/projects/${key}/sprints`),
  createSprint: (key: string, body: { name: string; goal?: string; starts_on?: string | null; ends_on?: string | null }) =>
    send<Sprint>("POST", `/projects/${key}/sprints`, body),
  updateSprint: (id: number, body: { name?: string; goal?: string; starts_on?: string | null; ends_on?: string | null }) =>
    send<Sprint>("PATCH", `/sprints/${id}`, body),
  deleteSprint: (id: number) => send<void>("DELETE", `/sprints/${id}`),
  startSprint: (id: number, body: { starts_on?: string; ends_on?: string }) => send<Sprint>("POST", `/sprints/${id}/start`, body),
  completeSprint: (id: number, body: CompleteDestination) =>
    send<{ sprint: Sprint; destination: Sprint | null; carried_count: number }>("POST", `/sprints/${id}/complete`, body),
  epics: (key: string) => items<EpicProgress>(`/projects/${key}/epics`),
  setCycleStatuses: (boardId: number, statusIds: number[]) =>
    send<Board>("PUT", `/boards/${boardId}/cycle-time-statuses`, { status_ids: statusIds }),
  report: <T>(name: string, f: ReportFilter, extra: Record<string, string> = {}) =>
    get<T>(`/metrics/${name}?${reportQuery(f, extra)}`),
  sprintProgress: (id: number) => get<{ sprint: Sprint; committed: number; days: SprintDay[] }>(`/sprints/${id}/progress`),
  sprintReport: (id: number) => get<SprintReport>(`/sprints/${id}/report`),
  epicReport: (key: string) => get<EpicReport>(`/tickets/${key}/epic-report`),

  links: (ticketKey: string) => items<ExternalLink>(`/tickets/${ticketKey}/links`),
  githubRules: (key: string) => get<GitHubRulesResponse>(`/projects/${key}/integrations/github`),
  setGithubRules: (key: string, body: Omit<GitHubRules, "configured">) =>
    send<GitHubRulesResponse>("PUT", `/projects/${key}/integrations/github`, body),
  clearGithubRules: (key: string) => send<void>("DELETE", `/projects/${key}/integrations/github`),
  webhooks: (key: string) =>
    get<{ items: WebhookEndpoint[]; events: string[]; can_encrypt: boolean }>(`/projects/${key}/webhooks`),
  createWebhook: (key: string, url: string, events: string[]) =>
    send<WebhookEndpoint>("POST", `/projects/${key}/webhooks`, { url, events }),
  updateWebhook: (id: number, patch: { url?: string; events?: string[]; active?: boolean }) =>
    send<WebhookEndpoint>("PATCH", `/webhooks/${id}`, patch),
  deleteWebhook: (id: number) => send<void>("DELETE", `/webhooks/${id}`),
  testWebhook: (id: number) => send<{ status: string }>("POST", `/webhooks/${id}/test`),
  deliveries: (id: number) => items<WebhookDelivery>(`/webhooks/${id}/deliveries`),
  redeliver: (id: number) => send<{ status: string }>("POST", `/webhook-deliveries/${id}/redeliver`),
  intakeTokens: (key: string) => items<IntakeToken>(`/projects/${key}/intake-tokens`),
  createIntakeToken: (key: string, name: string) => send<IntakeToken>("POST", `/projects/${key}/intake-tokens`, { name }),
  revokeIntakeToken: (id: number) => send<void>("DELETE", `/intake-tokens/${id}`),

  notifications: (query = "") => get<NotificationPage>(`/notifications${query}`),
  markNotificationRead: (id: number) => send<void>("POST", `/notifications/${id}/read`),
  markAllNotificationsRead: () => send<{ marked: number }>("POST", "/notifications/read-all"),
  runReminders: () => send<ReminderResult>("POST", "/reminders/run"),
  rankTicket: (key: string, body: { sprint_id?: number | null; before?: string; after?: string }) =>
    send<Ticket>("POST", `/tickets/${key}/rank`, body),
  boardBacklog: (id: number, query: URLSearchParams) => get<TicketList>(`/boards/${id}/backlog?${query.toString()}`),

  components: (key: string) => items<Component>(`/projects/${key}/components`),
  createComponent: (key: string, name: string, ownerTeamId: number | null) =>
    send<Component>("POST", `/projects/${key}/components`, { name, owner_team_id: ownerTeamId }),
  updateComponent: (id: number, patch: { name?: string; owner_team_id?: number | null }) =>
    send<Component>("PATCH", `/components/${id}`, patch),
  deleteComponent: (id: number) => send<void>("DELETE", `/components/${id}`),

  templates: (key: string) => items<Template>(`/projects/${key}/templates`),
  setTemplate: (key: string, type: TicketType, body: string, checklist: string[]) =>
    send<Template>("PUT", `/projects/${key}/templates/${type}`, { body, checklist }),
  deleteTemplate: (key: string, type: TicketType) => send<void>("DELETE", `/projects/${key}/templates/${type}`),

  filters: (key: string) => items<SavedFilter>(`/projects/${key}/filters`),
  saveFilter: (key: string, name: string, shared: boolean, params: Record<string, string>) =>
    send<SavedFilter>("POST", `/projects/${key}/filters`, { name, shared, params }),
  deleteFilter: (id: number) => send<void>("DELETE", `/filters/${id}`),

  tickets: (key: string, query: URLSearchParams) =>
    get<TicketList>(`/projects/${key}/tickets?${query.toString()}`),
  createTicket: (key: string, body: Record<string, unknown>) => send<Ticket>("POST", `/projects/${key}/tickets`, body),
  ticket: (key: string) => request<Ticket>("GET", `/tickets/${key}`),
  updateTicket: (key: string, body: Record<string, unknown>, etag: string | null) =>
    request<Ticket>("PATCH", `/tickets/${key}`, body, etag ? { "If-Match": etag } : {}),
  transition: (key: string, statusId: number) =>
    send<Ticket>("POST", `/tickets/${key}/transition`, { status_id: statusId }),
  deleteTicket: (key: string) => send<void>("DELETE", `/tickets/${key}`),
  comments: (key: string) => items<Comment>(`/tickets/${key}/comments`),
  addComment: (key: string, body: string) => send<Comment>("POST", `/tickets/${key}/comments`, { body }),
  history: (key: string) => items<HistoryEvent>(`/tickets/${key}/history`),
  addChecklistItem: (key: string, text: string) => send<ChecklistItem>("POST", `/tickets/${key}/checklist`, { text }),
  updateChecklistItem: (key: string, id: number, patch: { text?: string; done?: boolean }) =>
    send<ChecklistItem>("PATCH", `/tickets/${key}/checklist/${id}`, patch),
  deleteChecklistItem: (key: string, id: number) => send<void>("DELETE", `/tickets/${key}/checklist/${id}`),

  retros: (key: string) => items<Retro>(`/projects/${key}/retros`),
  retroTrends: (key: string) => get<RetroTrends>(`/projects/${key}/retro-trends`),
  retro: (id: number) => get<Retro>(`/retros/${id}`),
  createRetro: (sprintId: number) => send<Retro>("POST", `/sprints/${sprintId}/retro`),
  deleteRetro: (id: number) => send<void>("DELETE", `/retros/${id}`),
  setRetroGoal: (id: number, result: GoalResult | null, note: string) => send<Retro>("PUT", `/retros/${id}/goal`, { result, note }),
  retroData: (id: number) => get<RetroData>(`/retros/${id}/data`),
  retroBoard: (id: number) => get<RetroBoard>(`/retros/${id}/board`),
  earlierCards: (id: number, column: RetroColumn) => items<RetroRepeat>(`/retros/${id}/earlier-cards?column=${column}`),
  addRetroCard: (id: number, column: RetroColumn, body: string) => send<RetroBoard>("POST", `/retros/${id}/cards`, { column, body }),
  editRetroCard: (id: number, cardId: number, body: string) => send<RetroBoard>("PATCH", `/retros/${id}/cards/${cardId}`, { body }),
  deleteRetroCard: (id: number, cardId: number) => send<RetroBoard>("DELETE", `/retros/${id}/cards/${cardId}`),
  setCardRepeat: (id: number, cardId: number, repeatOf: number | null) =>
    send<RetroBoard>("PUT", `/retros/${id}/cards/${cardId}/repeat`, { repeat_of: repeatOf }),
  revealRetro: (id: number) => send<RetroBoard>("POST", `/retros/${id}/reveal`),
  mergeRetroCard: (id: number, cardId: number, into: number | null) => send<RetroBoard>("POST", `/retros/${id}/cards/${cardId}/merge`, { into }),
  setRetroDots: (id: number, cardId: number, dots: number) => send<RetroBoard>("PUT", `/retros/${id}/votes/${cardId}`, { dots }),
  setRetroPulse: (id: number, score: number | null) => send<RetroBoard>("PUT", `/retros/${id}/pulse`, { score }),
  retroActions: (id: number) => get<RetroActions>(`/retros/${id}/actions`),
  previousActions: (id: number) => get<PreviousActions>(`/retros/${id}/previous-actions`),
  addRetroAction: (id: number, body: NewRetroAction) => send<RetroActions>("POST", `/retros/${id}/actions`, body),
  removeRetroAction: (id: number, key: string) => send<RetroActions>("DELETE", `/retros/${id}/actions/${key}`),
  closeRetro: (id: number) => send<Retro>("POST", `/retros/${id}/close`),
  retroSettings: (key: string) => get<RetroSettings>(`/projects/${key}/retro-settings`),
  saveRetroSettings: (key: string, patch: Partial<RetroSettings>) => send<RetroSettings>("PUT", `/projects/${key}/retro-settings`, patch),
  groomingSessions: (key: string) => items<GroomingSession>(`/projects/${key}/grooming-sessions`),
  createGrooming: (key: string, name: string) => send<GroomingSession>("POST", `/projects/${key}/grooming-sessions`, { name }),
  grooming: (id: number) => get<GroomingDetail>(`/grooming-sessions/${id}`),
  renameGrooming: (id: number, name: string) => send<GroomingSession>("PATCH", `/grooming-sessions/${id}`, { name }),
  deleteGrooming: (id: number) => send<void>("DELETE", `/grooming-sessions/${id}`),
  startGrooming: (id: number) => send<GroomingSession>("POST", `/grooming-sessions/${id}/start`),
  closeGrooming: (id: number) => send<GroomingSession>("POST", `/grooming-sessions/${id}/close`),
  addGroomingTickets: (id: number, keys: string[]) => send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets`, { keys }),
  removeGroomingTicket: (id: number, key: string) => send<void>("DELETE", `/grooming-sessions/${id}/tickets/${key}`),
  moveGroomingTicket: (id: number, key: string, position: number) =>
    send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets/${key}/move`, { position }),
  openGroomingTicket: (id: number, key: string) => send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets/${key}/open`),
  voteGrooming: (id: number, key: string, card: number | "?") =>
    send<GroomingDetail>("PUT", `/grooming-sessions/${id}/tickets/${key}/vote`, card === "?" ? { unsure: true } : { points: card }),
  revealGrooming: (id: number, key: string) => send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets/${key}/reveal`),
  revoteGrooming: (id: number, key: string) => send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets/${key}/revote`),
  acceptGrooming: (id: number, key: string, points: number) =>
    send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets/${key}/accept`, { points }),
  skipGrooming: (id: number, key: string) => send<GroomingDetail>("POST", `/grooming-sessions/${id}/tickets/${key}/skip`),
};

export const canEdit = (p: Project) => p.your_role !== "viewer";
/** Settings are for project members (any explicit role) and org admins. */
export const canViewSettings = canEdit;
export const canDelete = (p: Project) =>
  p.your_role === "admin" || p.your_role === "maintainer" || p.your_role === "project_admin";
/** Workflow, board, component, and template configuration: maintainers and up. */
export const canConfigure = canDelete;
/** Creating, starting, and completing sprints: maintainers and up (FR-54). */
export const canManageSprints = canDelete;
/** Running a grooming session (queue, reveal, accept): maintainers and up. Voting needs canEdit. */
export const canManageGrooming = canDelete;
/** Running a sprint's retro (start, goal check, reveal, actions, close): maintainers and up. Writing and voting need canEdit. */
export const canManageRetro = canDelete;
export const canManage = (p: Project) => p.your_role === "admin" || p.your_role === "project_admin";

/** Mirrors the server's rule: a move is allowed to a global target, along an explicit transition, or to the same status. */
export function canMove(wf: Workflow, from: number, to: number): boolean {
  if (from === to) return true;
  if (wf.statuses.some((s) => s.id === to && s.is_global_target)) return true;
  return wf.transitions.some((t) => t.from_status_id === from && t.to_status_id === to);
}
