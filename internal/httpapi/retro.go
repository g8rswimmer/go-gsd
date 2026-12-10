package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func (s *Server) listRetros(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListRetros(r.Context(), s.OrgID, p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// createRetro starts the retro of the sprint in {sprintID}.
func (s *Server) createRetro(w http.ResponseWriter, r *http.Request) {
	sp, p, ok := s.loadSprint(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	t, err := s.Store.CreateRetro(r.Context(), s.OrgID, sp.ID, userFrom(r.Context()).ID)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "this sprint already has a retro")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

// sprintRetro answers with the retro of the sprint in {sprintID}, or 404.
func (s *Server) sprintRetro(w http.ResponseWriter, r *http.Request) {
	sp, _, ok := s.loadSprint(w, r)
	if !ok {
		return
	}
	id, err := s.Store.RetroForSprint(r.Context(), s.OrgID, sp.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	t, _, err := s.Store.GetRetro(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// loadRetro loads the retro named by {retroID} and its project.
func (s *Server) loadRetro(w http.ResponseWriter, r *http.Request) (domain.Retro, domain.Project, bool) {
	id, ok := pathID(w, r, "retroID")
	if !ok {
		return domain.Retro{}, domain.Project{}, false
	}
	t, projectID, err := s.Store.GetRetro(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return t, domain.Project{}, false
	}
	key, err := s.Store.ProjectKeyByID(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return t, domain.Project{}, false
	}
	return t, domain.Project{ID: projectID, Key: key}, true
}

// retroData is the sprint data step: the sprint's tickets and numbers, computed
// now while the retro is open and as the team saw them once it is closed.
func (s *Server) retroData(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.loadRetro(w, r)
	if !ok {
		return
	}
	d, err := s.Store.RetroData(r.Context(), s.OrgID, t.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) getRetro(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.loadRetro(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// setRetroGoal records the sprint goal check: {"result": "met"|"partly"|"not"|null, "note": "..."}.
func (s *Server) setRetroGoal(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	var req struct {
		Result *string `json:"result"`
		Note   string  `json:"note"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Result != nil && !domain.ValidGoalResult(*req.Result) {
		problem(w, http.StatusBadRequest, "result must be met, partly, or not")
		return
	}
	if err := domain.ValidateText("note", req.Note); err != nil {
		badRequest(w, err)
		return
	}
	updated, err := s.Store.SetRetroGoal(r.Context(), s.OrgID, t.ID, req.Result, req.Note)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteRetro(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	if err := s.Store.DeleteRetro(r.Context(), s.OrgID, t.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getRetroSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	cfg, err := s.Store.GetRetroSettings(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// putRetroSettings changes the fields sent and leaves the rest as they were.
func (s *Server) putRetroSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		ActionDueDays *int  `json:"action_due_days"`
		DotsPerPerson *int  `json:"dots_per_person"`
		PulseEnabled  *bool `json:"pulse_enabled"`
	}
	if !decode(w, r, &req) {
		return
	}
	cfg, err := s.Store.GetRetroSettings(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if req.ActionDueDays != nil {
		cfg.ActionDueDays = *req.ActionDueDays
	}
	if req.DotsPerPerson != nil {
		cfg.DotsPerPerson = *req.DotsPerPerson
	}
	if req.PulseEnabled != nil {
		cfg.PulseEnabled = *req.PulseEnabled
	}
	if err := domain.ValidateRetroSettings(cfg); err != nil {
		badRequest(w, err)
		return
	}
	saved, err := s.Store.SetRetroSettings(r.Context(), p.ID, cfg)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
