package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func (s *Server) listTickets(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	f, err := parseTicketFilter(r.URL.Query(), p.Key)
	if err != nil {
		badRequest(w, err)
		return
	}
	tickets, next, err := s.Store.ListTickets(r.Context(), p.ID, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	resp := map[string]any{"items": tickets, "next_cursor": nil}
	if next != 0 {
		resp["next_cursor"] = next
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) createTicket(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	var req struct {
		Type        domain.TicketType `json:"type"`
		Title       string            `json:"title"`
		Description string            `json:"description"`
		Priority    domain.Priority   `json:"priority"`
		StatusID    *int64            `json:"status_id"`
		AssigneeID  *int64            `json:"assignee_id"`
		ParentKey   *string           `json:"parent_key"`
		Points      *int              `json:"points"`
		Labels      []string          `json:"labels"`
		DueDate     *string           `json:"due_date"`
		ComponentID *int64            `json:"component_id"`
		Checklist   *[]string         `json:"checklist"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Type == "" {
		req.Type = domain.TypeTask
	}
	if req.Priority == "" {
		req.Priority = domain.PriorityMedium
	}
	if !req.Type.Valid() {
		problem(w, http.StatusBadRequest, "type must be epic, story, task, bug, or sub-task")
		return
	}
	if !req.Priority.Valid() {
		problem(w, http.StatusBadRequest, "priority must be lowest, low, medium, high, or highest")
		return
	}
	if err := firstErr(
		domain.ValidateTitle(req.Title),
		domain.ValidateText("description", req.Description),
	); err != nil {
		badRequest(w, err)
		return
	}
	if req.Points != nil {
		if err := domain.ValidatePoints(*req.Points); err != nil {
			badRequest(w, err)
			return
		}
	}
	labels, err := domain.NormalizeLabels(req.Labels)
	if err != nil {
		badRequest(w, err)
		return
	}
	if req.ParentKey != nil {
		k := strings.ToUpper(strings.TrimSpace(*req.ParentKey))
		req.ParentKey = &k
	}
	if req.DueDate != nil {
		if _, err := domain.ValidateDueDate(*req.DueDate); err != nil {
			badRequest(w, err)
			return
		}
	}
	var checklist *[]string
	if req.Checklist != nil {
		items, err := domain.NormalizeChecklist(*req.Checklist)
		if err != nil {
			badRequest(w, err)
			return
		}
		checklist = &items
	}

	t, err := s.Store.CreateTicket(r.Context(), store.CreateTicketInput{
		OrgID:       s.OrgID,
		ProjectID:   p.ID,
		ActorID:     userFrom(r.Context()).ID,
		Type:        req.Type,
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
		Priority:    req.Priority,
		StatusID:    req.StatusID,
		AssigneeID:  req.AssigneeID,
		ParentKey:   req.ParentKey,
		Points:      req.Points,
		Labels:      labels,
		DueDate:     req.DueDate,
		ComponentID: req.ComponentID,
		Checklist:   checklist,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(t.UpdatedAt))
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) getTicket(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	t, err := s.Store.GetTicket(r.Context(), p.ID, number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(t.UpdatedAt))
	writeJSON(w, http.StatusOK, t)
}

type patchTicketRequest struct {
	Title       domain.Optional[string]            `json:"title"`
	Description domain.Optional[string]            `json:"description"`
	Type        domain.Optional[domain.TicketType] `json:"type"`
	Priority    domain.Optional[domain.Priority]   `json:"priority"`
	AssigneeID  domain.Optional[int64]             `json:"assignee_id"`
	ParentKey   domain.Optional[string]            `json:"parent_key"`
	Points      domain.Optional[int]               `json:"points"`
	Labels      domain.Optional[[]string]          `json:"labels"`
	DueDate     domain.Optional[string]            `json:"due_date"`
	ComponentID domain.Optional[int64]             `json:"component_id"`
}

// toPatch validates the request and converts it for the store.
func (req patchTicketRequest) toPatch() (store.TicketPatch, error) {
	var p store.TicketPatch
	if req.Title.Set {
		if !req.Title.Valid {
			return p, errors.New("title cannot be null")
		}
		if err := domain.ValidateTitle(req.Title.Value); err != nil {
			return p, err
		}
		req.Title.Value = strings.TrimSpace(req.Title.Value)
	}
	if req.Description.Set {
		if err := domain.ValidateText("description", req.Description.Value); err != nil {
			return p, err
		}
	}
	if req.Type.Set && (!req.Type.Valid || !req.Type.Value.Valid()) {
		return p, errors.New("type must be epic, story, task, bug, or sub-task")
	}
	if req.Priority.Set && (!req.Priority.Valid || !req.Priority.Value.Valid()) {
		return p, errors.New("priority must be lowest, low, medium, high, or highest")
	}
	if req.Points.Set && req.Points.Valid {
		if err := domain.ValidatePoints(req.Points.Value); err != nil {
			return p, err
		}
	}
	if req.ParentKey.Set && req.ParentKey.Valid {
		req.ParentKey.Value = strings.ToUpper(strings.TrimSpace(req.ParentKey.Value))
	}
	if req.DueDate.Set && req.DueDate.Valid {
		if _, err := domain.ValidateDueDate(req.DueDate.Value); err != nil {
			return p, err
		}
	}
	if req.Labels.Set {
		labels, err := domain.NormalizeLabels(req.Labels.Value) // null becomes an empty list
		if err != nil {
			return p, err
		}
		req.Labels.Value = labels
	}
	return store.TicketPatch{
		Title: req.Title, Description: req.Description, Type: req.Type, Priority: req.Priority,
		AssigneeID: req.AssigneeID, ParentKey: req.ParentKey, Points: req.Points, Labels: req.Labels,
		DueDate: req.DueDate, ComponentID: req.ComponentID,
	}, nil
}

func (s *Server) updateTicket(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	ifMatch, ok := parseIfMatch(r)
	if !ok {
		problem(w, http.StatusBadRequest, "malformed If-Match header")
		return
	}
	var req patchTicketRequest
	if !decode(w, r, &req) {
		return
	}
	patch, err := req.toPatch()
	if err != nil {
		badRequest(w, err)
		return
	}
	t, err := s.Store.UpdateTicket(r.Context(), s.OrgID, p.ID, number, userFrom(r.Context()).ID, patch, ifMatch)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(t.UpdatedAt))
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) deleteTicket(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermTicketDelete) {
		return
	}
	if err := s.Store.DeleteTicket(r.Context(), p.ID, number); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) transitionTicket(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	var req struct {
		StatusID int64 `json:"status_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.StatusID <= 0 {
		problem(w, http.StatusBadRequest, "status_id is required")
		return
	}
	t, err := s.Store.TransitionTicket(r.Context(), p.ID, number, userFrom(r.Context()).ID, req.StatusID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(t.UpdatedAt))
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.GetTicket(r.Context(), p.ID, number); err != nil {
		s.fail(w, r, err)
		return
	}
	comments, err := s.Store.ListComments(r.Context(), p.ID, number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": comments})
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Body) == "" {
		problem(w, http.StatusBadRequest, "body is required")
		return
	}
	if err := domain.ValidateText("body", req.Body); err != nil {
		badRequest(w, err)
		return
	}
	c, err := s.Store.AddComment(r.Context(), p.ID, number, userFrom(r.Context()).ID, req.Body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) listHistory(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.GetTicket(r.Context(), p.ID, number); err != nil {
		s.fail(w, r, err)
		return
	}
	events, err := s.Store.ListEvents(r.Context(), p.ID, number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": events})
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
