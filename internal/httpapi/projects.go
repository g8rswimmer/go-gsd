package httpapi

import (
	"errors"
	"net/http"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// projectView is a project plus the caller's relationship to it. YourRole is
// the explicit project role, "admin" for org admins, or "viewer".
type projectView struct {
	domain.Project
	YourRole string `json:"your_role"`
}

func yourRole(u domain.User, explicit domain.ProjectRole) string {
	switch {
	case u.Role == domain.RoleAdmin:
		return "admin"
	case explicit == "":
		return "viewer"
	default:
		return string(explicit)
	}
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	projects, err := s.Store.ListProjects(r.Context(), s.OrgID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	roles, err := s.Store.ProjectRolesForUser(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]projectView, len(projects))
	for i, p := range projects {
		items[i] = projectView{Project: p, YourRole: yourRole(u, roles[p.ID])}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		TeamID *int64 `json:"team_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !domain.ValidProjectKey(req.Key) {
		problem(w, http.StatusBadRequest, "key must be 2-10 uppercase letters or digits, starting with a letter")
		return
	}
	if err := domain.ValidateName("name", req.Name); err != nil {
		badRequest(w, err)
		return
	}
	u := userFrom(r.Context())
	p, err := s.Store.CreateProject(r.Context(), s.OrgID, req.Key, req.Name, req.TeamID, u.ID)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a project with that key already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, projectView{Project: p, YourRole: yourRole(u, domain.ProjectAdmin)})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	role, ok := s.projectRole(w, r, p)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, projectView{Project: p, YourRole: yourRole(userFrom(r.Context()), role)})
}

func (s *Server) getWorkflow(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	statuses, err := s.Store.ListStatuses(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"statuses": statuses})
}

func (s *Server) listProjectMembers(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	members, err := s.Store.ListProjectMembers(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": members})
}

func (s *Server) setProjectMember(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	userID, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermProjectManage) {
		return
	}
	var req struct {
		Role domain.ProjectRole `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Role.Valid() {
		problem(w, http.StatusBadRequest, "role must be contributor, maintainer, or project_admin")
		return
	}
	if err := s.Store.SetProjectMember(r.Context(), s.OrgID, p.ID, userID, req.Role); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeProjectMember(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	userID, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermProjectManage) {
		return
	}
	if err := s.Store.RemoveProjectMember(r.Context(), p.ID, userID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
