import { useOutletContext } from "react-router-dom";
import type { Component, Project, Team, Template, User, Workflow } from "./api";

/** What the project layout shares with the pages inside it. */
export interface ProjectCtx {
  project: Project;
  workflow: Workflow;
  users: User[];
  teams: Team[];
  components: Component[];
  templates: Template[];
  /** Bumps whenever a ticket is created, so pages reload their data. */
  token: number;
  /** Re-reads workflow, components, and templates after a settings change. */
  reloadMeta: () => void;
}

export const useProjectCtx = () => useOutletContext<ProjectCtx>();
