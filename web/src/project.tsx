import { useOutletContext } from "react-router-dom";
import { api, type Component, type Project, type Team, type Template, type User, type Workflow } from "./api";
import { useLoad } from "./ui";

/** What a project layout shares with the pages inside it. */
export interface ProjectCtx {
  project: Project;
  workflow: Workflow;
  users: User[];
  teams: Team[];
  components: Component[];
  templates: Template[];
  /** Bumps whenever a ticket is created or changed, so pages reload their data. */
  token: number;
  /** Re-reads workflow, components, and templates after a settings change. */
  reloadMeta: () => void;
}

export const useProjectCtx = () => useOutletContext<ProjectCtx>();

/** Loads everything a project's pages need. ctx is null until all of it has arrived. */
export function useProjectData(key: string, token: number): { ctx: ProjectCtx | null; error: string | null } {
  const project = useLoad(() => api.project(key), [key]);
  const workflow = useLoad(() => api.workflow(key), [key]);
  const users = useLoad(() => api.users(), []);
  const teams = useLoad(() => api.teams(), []);
  const components = useLoad(() => api.components(key), [key]);
  const templates = useLoad(() => api.templates(key), [key]);

  const error = project.error ?? workflow.error ?? users.error ?? teams.error ?? components.error ?? templates.error;
  if (error) return { ctx: null, error };
  if (!project.data || !workflow.data || !users.data || !teams.data || !components.data || !templates.data) {
    return { ctx: null, error: null };
  }
  return {
    error: null,
    ctx: {
      project: project.data,
      workflow: workflow.data,
      users: users.data,
      teams: teams.data,
      components: components.data,
      templates: templates.data,
      token,
      reloadMeta: () => {
        workflow.reload();
        components.reload();
        templates.reload();
      },
    },
  };
}
