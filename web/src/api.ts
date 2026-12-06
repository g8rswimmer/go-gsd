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
  status_since: string;
  created_at: string;
  updated_at: string;
  resolved_at: string | null;
}
export interface Comment {
  id: number;
  author: UserRef;
  body: string;
  created_at: string;
}
export interface HistoryEvent {
  id: number;
  actor: UserRef;
  type: "created" | "field_changed" | "status_changed" | "comment_added";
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
  teams: () => items<Team>("/teams"),

  projects: () => items<Project>("/projects"),
  project: (key: string) => get<Project>(`/projects/${key}`),
  createProject: (key: string, name: string) => send<Project>("POST", "/projects", { key, name }),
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
  createBoard: (key: string, name: string) => send<Board>("POST", `/projects/${key}/boards`, { name }),
  renameBoard: (id: number, name: string) => send<Board>("PATCH", `/boards/${id}`, { name }),
  deleteBoard: (id: number) => send<void>("DELETE", `/boards/${id}`),
  setColumns: (id: number, columns: ColumnInput[]) => send<Board>("PUT", `/boards/${id}/columns`, { columns }),
  boardView: (id: number, query: URLSearchParams) => get<BoardView>(`/boards/${id}/view?${query.toString()}`),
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
};

export const canEdit = (p: Project) => p.your_role !== "viewer";
/** Settings are for project members (any explicit role) and org admins. */
export const canViewSettings = canEdit;
export const canDelete = (p: Project) =>
  p.your_role === "admin" || p.your_role === "maintainer" || p.your_role === "project_admin";
/** Workflow, board, component, and template configuration: maintainers and up. */
export const canConfigure = canDelete;
export const canManage = (p: Project) => p.your_role === "admin" || p.your_role === "project_admin";

/** Mirrors the server's rule: a move is allowed to a global target, along an explicit transition, or to the same status. */
export function canMove(wf: Workflow, from: number, to: number): boolean {
  if (from === to) return true;
  if (wf.statuses.some((s) => s.id === to && s.is_global_target)) return true;
  return wf.transitions.some((t) => t.from_status_id === from && t.to_status_id === to);
}
