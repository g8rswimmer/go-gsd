export type OrgRole = "admin" | "member";
export type ProjectRole = "contributor" | "maintainer" | "project_admin";
export type TicketType = "epic" | "story" | "task" | "bug" | "sub-task";
export type Priority = "lowest" | "low" | "medium" | "high" | "highest";
export type Category = "todo" | "in_progress" | "done";

export const TICKET_TYPES: TicketType[] = ["epic", "story", "task", "bug", "sub-task"];
export const PRIORITIES: Priority[] = ["lowest", "low", "medium", "high", "highest"];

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
}
export interface StatusRef {
  id: number;
  name: string;
  category: Category;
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

export const api = {
  login: (email: string, password: string) => send<User>("POST", "/auth/login", { email, password }),
  logout: () => send<void>("POST", "/auth/logout"),
  me: () => get<User>("/me"),
  users: () => get<{ items: User[] }>("/users").then((r) => r.items),

  projects: () => get<{ items: Project[] }>("/projects").then((r) => r.items),
  project: (key: string) => get<Project>(`/projects/${key}`),
  createProject: (key: string, name: string) => send<Project>("POST", "/projects", { key, name }),
  workflow: (key: string) => get<{ statuses: Status[] }>(`/projects/${key}/workflow`).then((r) => r.statuses),
  members: (key: string) => get<{ items: Member[] }>(`/projects/${key}/members`).then((r) => r.items),
  setMember: (key: string, userId: number, role: ProjectRole) =>
    send<void>("PUT", `/projects/${key}/members/${userId}`, { role }),
  removeMember: (key: string, userId: number) => send<void>("DELETE", `/projects/${key}/members/${userId}`),

  tickets: (key: string, query: URLSearchParams) =>
    get<TicketList>(`/projects/${key}/tickets?${query.toString()}`),
  createTicket: (key: string, body: Record<string, unknown>) => send<Ticket>("POST", `/projects/${key}/tickets`, body),
  ticket: (key: string) => request<Ticket>("GET", `/tickets/${key}`),
  updateTicket: (key: string, body: Record<string, unknown>, etag: string | null) =>
    request<Ticket>("PATCH", `/tickets/${key}`, body, etag ? { "If-Match": etag } : {}),
  transition: (key: string, statusId: number) =>
    send<Ticket>("POST", `/tickets/${key}/transition`, { status_id: statusId }),
  deleteTicket: (key: string) => send<void>("DELETE", `/tickets/${key}`),
  comments: (key: string) => get<{ items: Comment[] }>(`/tickets/${key}/comments`).then((r) => r.items),
  addComment: (key: string, body: string) => send<Comment>("POST", `/tickets/${key}/comments`, { body }),
  history: (key: string) => get<{ items: HistoryEvent[] }>(`/tickets/${key}/history`).then((r) => r.items),
};

export const canEdit = (p: Project) => p.your_role !== "viewer";
/** Settings are for project members (any explicit role) and org admins. */
export const canViewSettings = canEdit;
export const canDelete = (p: Project) =>
  p.your_role === "admin" || p.your_role === "maintainer" || p.your_role === "project_admin";
export const canManage = (p: Project) => p.your_role === "admin" || p.your_role === "project_admin";
