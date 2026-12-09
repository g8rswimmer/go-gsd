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

func (s *Server) listGroomingSessions(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	items, err := s.Store.ListGroomingSessions(r.Context(), s.OrgID, p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) createGroomingSession(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateName("name", req.Name); err != nil {
		badRequest(w, err)
		return
	}
	g, err := s.Store.CreateGroomingSession(r.Context(), s.OrgID, p.ID, userFrom(r.Context()).ID, strings.TrimSpace(req.Name))
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a grooming session with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

// loadGrooming loads the session named by {sessionID} and its project.
func (s *Server) loadGrooming(w http.ResponseWriter, r *http.Request) (domain.GroomingSession, domain.Project, bool) {
	id, ok := pathID(w, r, "sessionID")
	if !ok {
		return domain.GroomingSession{}, domain.Project{}, false
	}
	g, projectID, err := s.Store.GetGroomingSession(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return g, domain.Project{}, false
	}
	key, err := s.Store.ProjectKeyByID(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return g, domain.Project{}, false
	}
	return g, domain.Project{ID: projectID, Key: key}, true
}

func (s *Server) getGroomingSession(w http.ResponseWriter, r *http.Request) {
	g, _, ok := s.loadGrooming(w, r)
	if !ok {
		return
	}
	d, err := s.Store.GroomingDetail(r.Context(), s.OrgID, g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) updateGroomingSession(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateName("name", req.Name); err != nil {
		badRequest(w, err)
		return
	}
	updated, err := s.Store.RenameGroomingSession(r.Context(), s.OrgID, g.ID, strings.TrimSpace(req.Name))
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a grooming session with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteGroomingSession(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	if err := s.Store.DeleteGroomingSession(r.Context(), s.OrgID, g.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) startGroomingSession(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	started, err := s.Store.StartGroomingSession(r.Context(), s.OrgID, g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, started)
}

func (s *Server) closeGroomingSession(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	closed, err := s.Store.CloseGroomingSession(r.Context(), s.OrgID, g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, closed)
}

// groomingTicketNumber parses {ticketKey} and checks it belongs to the project.
func groomingTicketNumber(w http.ResponseWriter, p domain.Project, key string) (int64, bool) {
	pk, n, err := domain.ParseTicketKey(strings.ToUpper(key))
	if err != nil || pk != p.Key {
		problem(w, http.StatusBadRequest, "ticket "+key+" is not in project "+p.Key)
		return 0, false
	}
	return n, true
}

func (s *Server) addGroomingTickets(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	var req struct {
		Keys []string `json:"keys"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Keys) == 0 || len(req.Keys) > 200 {
		problem(w, http.StatusBadRequest, "keys must list between 1 and 200 tickets")
		return
	}
	numbers := make([]int64, 0, len(req.Keys))
	for _, k := range req.Keys {
		n, ok := groomingTicketNumber(w, p, k)
		if !ok {
			return
		}
		numbers = append(numbers, n)
	}
	if _, err := s.Store.AddGroomingTickets(r.Context(), s.OrgID, g.ID, p.ID, numbers); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.Store.GroomingDetail(r.Context(), s.OrgID, g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) removeGroomingTicket(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	n, ok := groomingTicketNumber(w, p, chi.URLParam(r, "ticketKey"))
	if !ok {
		return
	}
	if err := s.Store.RemoveGroomingTicket(r.Context(), s.OrgID, g.ID, p.ID, n); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) moveGroomingTicket(w http.ResponseWriter, r *http.Request) {
	g, p, ok := s.loadGrooming(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermGroomManage) {
		return
	}
	n, ok := groomingTicketNumber(w, p, chi.URLParam(r, "ticketKey"))
	if !ok {
		return
	}
	var req struct {
		Position int `json:"position"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Store.MoveGroomingTicket(r.Context(), s.OrgID, g.ID, p.ID, n, req.Position); err != nil {
		s.fail(w, r, err)
		return
	}
	d, err := s.Store.GroomingDetail(r.Context(), s.OrgID, g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}
