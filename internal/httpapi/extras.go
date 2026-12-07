package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// ---- Components ---------------------------------------------------------

func (s *Server) listComponents(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListComponents(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createComponent(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Name        string `json:"name"`
		OwnerTeamID *int64 `json:"owner_team_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateName("name", req.Name); err != nil {
		badRequest(w, err)
		return
	}
	c, err := s.Store.CreateComponent(r.Context(), s.OrgID, p.ID, strings.TrimSpace(req.Name), req.OwnerTeamID)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a component with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// componentProject loads the project of the component named by {componentID}
// and checks the caller may configure it.
func (s *Server) componentProject(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(w, r, "componentID")
	if !ok {
		return 0, false
	}
	projectID, err := s.Store.ComponentProject(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return 0, false
	}
	key, err := s.Store.ProjectKeyByID(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return 0, false
	}
	if !s.authorize(w, r, domain.Project{ID: projectID, Key: key}, auth.PermConfigure) {
		return 0, false
	}
	return id, true
}

func (s *Server) updateComponent(w http.ResponseWriter, r *http.Request) {
	id, ok := s.componentProject(w, r)
	if !ok {
		return
	}
	var req struct {
		Name        *string                `json:"name"`
		OwnerTeamID domain.Optional[int64] `json:"owner_team_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	patch := store.ComponentPatch{OwnerTeam: req.OwnerTeamID}
	if req.Name != nil {
		if err := domain.ValidateName("name", *req.Name); err != nil {
			badRequest(w, err)
			return
		}
		n := strings.TrimSpace(*req.Name)
		patch.Name = &n
	}
	c, err := s.Store.UpdateComponent(r.Context(), s.OrgID, id, patch)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a component with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) deleteComponent(w http.ResponseWriter, r *http.Request) {
	id, ok := s.componentProject(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteComponent(r.Context(), s.OrgID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Templates ----------------------------------------------------------

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListTemplates(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func templateType(w http.ResponseWriter, r *http.Request) (domain.TicketType, bool) {
	t := domain.TicketType(chi.URLParam(r, "type"))
	if !t.Valid() {
		problem(w, http.StatusBadRequest, "type must be epic, story, task, bug, or sub-task")
		return "", false
	}
	return t, true
}

func (s *Server) setTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	typ, ok := templateType(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Body      string   `json:"body"`
		Checklist []string `json:"checklist"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateText("body", req.Body); err != nil {
		badRequest(w, err)
		return
	}
	checklist, err := domain.NormalizeChecklist(req.Checklist)
	if err != nil {
		badRequest(w, err)
		return
	}
	if strings.TrimSpace(req.Body) == "" && len(checklist) == 0 {
		problem(w, http.StatusBadRequest, "a template needs a body or at least one checklist step")
		return
	}
	t := domain.Template{Type: typ, Body: req.Body, Checklist: checklist}
	if err := s.Store.SetTemplate(r.Context(), p.ID, t); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	typ, ok := templateType(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	if err := s.Store.DeleteTemplate(r.Context(), p.ID, typ); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Checklist ----------------------------------------------------------

func (s *Server) addChecklistItem(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateChecklistText(req.Text); err != nil {
		badRequest(w, err)
		return
	}
	item, err := s.Store.AddChecklistItem(r.Context(), p.ID, number, userFrom(r.Context()).ID, strings.TrimSpace(req.Text))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) updateChecklistItem(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	itemID, ok := pathID(w, r, "itemID")
	if !ok || !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	var req struct {
		Text *string `json:"text"`
		Done *bool   `json:"done"`
	}
	if !decode(w, r, &req) {
		return
	}
	patch := store.ChecklistPatch{Done: req.Done}
	if req.Text != nil {
		if err := domain.ValidateChecklistText(*req.Text); err != nil {
			badRequest(w, err)
			return
		}
		t := strings.TrimSpace(*req.Text)
		patch.Text = &t
	}
	item, err := s.Store.UpdateChecklistItem(r.Context(), p.ID, number, userFrom(r.Context()).ID, itemID, patch)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteChecklistItem(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	itemID, ok := pathID(w, r, "itemID")
	if !ok || !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	if err := s.Store.DeleteChecklistItem(r.Context(), p.ID, number, userFrom(r.Context()).ID, itemID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Saved filters ------------------------------------------------------

func (s *Server) listFilters(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListSavedFilters(r.Context(), p.ID, userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// createFilter saves a filter. Anyone can keep personal filters (they are
// preferences, not project changes); sharing one with the project needs the
// right to write tickets.
func (s *Server) createFilter(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	var req struct {
		Name   string            `json:"name"`
		Shared bool              `json:"shared"`
		Params map[string]string `json:"params"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := firstErr(domain.ValidateName("name", req.Name), domain.ValidateFilterParams(req.Params)); err != nil {
		badRequest(w, err)
		return
	}
	if req.Shared && !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	u := userFrom(r.Context())
	f, err := s.Store.CreateSavedFilter(r.Context(), s.OrgID, p.ID, u.ID, strings.TrimSpace(req.Name), req.Shared, req.Params)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "you already have a filter with that name in this project")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

// deleteFilter removes a filter its owner made, or a shared filter on behalf of
// project maintainers.
func (s *Server) deleteFilter(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "filterID")
	if !ok {
		return
	}
	u := userFrom(r.Context())
	ownerID, shared, projectID, err := s.Store.SavedFilterOwner(r.Context(), s.OrgID, id, u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if ownerID != u.ID {
		role, err := s.Store.ProjectRole(r.Context(), projectID, u.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !shared || !auth.Allowed(u.Role, role, auth.PermConfigure) {
			problem(w, http.StatusForbidden, "only the owner or a project maintainer can delete this filter")
			return
		}
	}
	if err := s.Store.DeleteSavedFilter(r.Context(), s.OrgID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
