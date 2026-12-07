package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func (s *Server) listSprints(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	sprints, err := s.Store.ListSprints(r.Context(), s.OrgID, p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": sprints})
}

func (s *Server) listEpics(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	epics, err := s.Store.ListEpics(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": epics})
}

func (s *Server) createSprint(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermSprintManage) {
		return
	}
	var req struct {
		Name     string  `json:"name"`
		Goal     string  `json:"goal"`
		StartsOn *string `json:"starts_on"`
		EndsOn   *string `json:"ends_on"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := firstErr(domain.ValidateName("name", req.Name), domain.ValidateText("goal", req.Goal), domain.ValidateSprintDates(req.StartsOn, req.EndsOn)); err != nil {
		badRequest(w, err)
		return
	}
	sp, err := s.Store.CreateSprint(r.Context(), s.OrgID, p.ID, strings.TrimSpace(req.Name), req.Goal, req.StartsOn, req.EndsOn)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a sprint with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sp)
}

// loadSprint loads the sprint named by {sprintID} and the project it belongs to.
func (s *Server) loadSprint(w http.ResponseWriter, r *http.Request) (domain.Sprint, domain.Project, bool) {
	id, ok := pathID(w, r, "sprintID")
	if !ok {
		return domain.Sprint{}, domain.Project{}, false
	}
	sp, projectID, err := s.Store.GetSprint(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return domain.Sprint{}, domain.Project{}, false
	}
	key, err := s.Store.ProjectKeyByID(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return domain.Sprint{}, domain.Project{}, false
	}
	return sp, domain.Project{ID: projectID, Key: key}, true
}

func (s *Server) getSprint(w http.ResponseWriter, r *http.Request) {
	sp, _, ok := s.loadSprint(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func (s *Server) updateSprint(w http.ResponseWriter, r *http.Request) {
	sp, p, ok := s.loadSprint(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermSprintManage) {
		return
	}
	var req struct {
		Name     *string                 `json:"name"`
		Goal     *string                 `json:"goal"`
		StartsOn domain.Optional[string] `json:"starts_on"`
		EndsOn   domain.Optional[string] `json:"ends_on"`
	}
	if !decode(w, r, &req) {
		return
	}
	patch := store.SprintPatch{Goal: req.Goal, StartsOn: req.StartsOn, EndsOn: req.EndsOn}
	if req.Name != nil {
		if err := domain.ValidateName("name", *req.Name); err != nil {
			badRequest(w, err)
			return
		}
		n := strings.TrimSpace(*req.Name)
		patch.Name = &n
	}
	if req.Goal != nil {
		if err := domain.ValidateText("goal", *req.Goal); err != nil {
			badRequest(w, err)
			return
		}
	}
	updated, err := s.Store.UpdateSprint(r.Context(), s.OrgID, sp.ID, patch)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a sprint with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteSprint(w http.ResponseWriter, r *http.Request) {
	sp, p, ok := s.loadSprint(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermSprintManage) {
		return
	}
	if err := s.Store.DeleteSprint(r.Context(), s.OrgID, sp.ID, userFrom(r.Context()).ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) startSprint(w http.ResponseWriter, r *http.Request) {
	sp, p, ok := s.loadSprint(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermSprintManage) {
		return
	}
	var req struct {
		StartsOn *string `json:"starts_on"`
		EndsOn   *string `json:"ends_on"`
	}
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateSprintDates(req.StartsOn, req.EndsOn); err != nil {
		badRequest(w, err)
		return
	}
	started, err := s.Store.StartSprint(r.Context(), s.OrgID, sp.ID, req.StartsOn, req.EndsOn)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, started)
}

func (s *Server) completeSprint(w http.ResponseWriter, r *http.Request) {
	sp, p, ok := s.loadSprint(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermSprintManage) {
		return
	}
	var req struct {
		Destination string `json:"destination"`
		SprintID    int64  `json:"sprint_id"`
		NewSprint   *struct {
			Name     string  `json:"name"`
			Goal     string  `json:"goal"`
			StartsOn *string `json:"starts_on"`
			EndsOn   *string `json:"ends_on"`
		} `json:"new_sprint"`
	}
	if !decode(w, r, &req) {
		return
	}
	dest := store.CompleteDest{Kind: req.Destination, SprintID: req.SprintID}
	switch req.Destination {
	case store.DestBacklog:
	case store.DestSprint:
		if req.SprintID <= 0 {
			problem(w, http.StatusBadRequest, "sprint_id is required when moving unfinished tickets to a sprint")
			return
		}
	case store.DestNewSprint:
		if req.NewSprint == nil {
			problem(w, http.StatusBadRequest, "new_sprint is required when creating a sprint for unfinished tickets")
			return
		}
		if err := firstErr(domain.ValidateName("new sprint name", req.NewSprint.Name), domain.ValidateText("goal", req.NewSprint.Goal)); err != nil {
			badRequest(w, err)
			return
		}
		dest.NewName, dest.NewGoal = strings.TrimSpace(req.NewSprint.Name), req.NewSprint.Goal
		dest.NewStarts, dest.NewEnds = req.NewSprint.StartsOn, req.NewSprint.EndsOn
	default:
		problem(w, http.StatusBadRequest, "destination must be backlog, sprint, or new_sprint")
		return
	}
	res, err := s.Store.CompleteSprint(r.Context(), s.OrgID, sp.ID, userFrom(r.Context()).ID, dest)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sprint": res.Sprint, "destination": res.Destination, "carried_count": res.CarriedCount,
	})
}

// rankTicket reorders a ticket and/or moves it between the backlog and sprints.
// Contributors may do this (FR-65: "rank, add tickets to sprints"), including
// into or out of an active sprint, which records a scope change.
func (s *Server) rankTicket(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermTicketWrite) {
		return
	}
	var req struct {
		SprintID domain.Optional[int64] `json:"sprint_id"`
		Before   *string                `json:"before"`
		After    *string                `json:"after"`
	}
	if !decode(w, r, &req) {
		return
	}
	in := store.RankInput{SprintSet: req.SprintID.Set}
	if req.SprintID.Set && req.SprintID.Valid {
		id := req.SprintID.Value
		in.SprintID = &id
	}
	for _, n := range []struct {
		key *string
		dst **int64
	}{{req.Before, &in.BeforeNumber}, {req.After, &in.AfterNumber}} {
		if n.key == nil {
			continue
		}
		pk, num, err := domain.ParseTicketKey(strings.ToUpper(strings.TrimSpace(*n.key)))
		if err != nil || pk != p.Key {
			problem(w, http.StatusBadRequest, "before and after must be ticket keys in this project")
			return
		}
		*n.dst = &num
	}
	t, err := s.Store.RankTicket(r.Context(), s.OrgID, p.ID, number, userFrom(r.Context()).ID, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// planning returns the scrum backlog page's data: sprints with their tickets,
// then the ranked backlog.
func (s *Server) planning(w http.ResponseWriter, r *http.Request) {
	b, p, ok := s.loadBoard(w, r)
	if !ok {
		return
	}
	if b.Type != domain.BoardScrum {
		problem(w, http.StatusBadRequest, "planning is for scrum boards; this is a kanban board, use its backlog")
		return
	}
	f, err := parseTicketFilter(r.URL.Query(), b.ProjectKey)
	if err != nil {
		badRequest(w, err)
		return
	}
	var after *int64
	if v := r.URL.Query().Get("after_rank"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			problem(w, http.StatusBadRequest, "invalid after_rank")
			return
		}
		after = &n
	}
	view, err := s.Store.PlanningView(r.Context(), s.OrgID, p.ID, f, f.Limit, after)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
