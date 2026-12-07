package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// ---- Workflow -----------------------------------------------------------

func (s *Server) getWorkflow(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	wf, err := s.Store.GetWorkflow(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, wf)
}

func (s *Server) addStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Name           string                `json:"name"`
		Category       domain.StatusCategory `json:"category"`
		IsGlobalTarget bool                  `json:"is_global_target"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := firstErr(domain.ValidateName("name", req.Name), domain.ValidateStatusCategory(req.Category)); err != nil {
		badRequest(w, err)
		return
	}
	st, err := s.Store.AddStatus(r.Context(), p.ID, strings.TrimSpace(req.Name), req.Category, req.IsGlobalTarget)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a status with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	statusID, ok := pathID(w, r, "statusID")
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Name           *string                `json:"name"`
		Category       *domain.StatusCategory `json:"category"`
		IsGlobalTarget *bool                  `json:"is_global_target"`
	}
	if !decode(w, r, &req) {
		return
	}
	patch := store.StatusPatch{Category: req.Category, Global: req.IsGlobalTarget}
	if req.Name != nil {
		if err := domain.ValidateName("name", *req.Name); err != nil {
			badRequest(w, err)
			return
		}
		n := strings.TrimSpace(*req.Name)
		patch.Name = &n
	}
	if req.Category != nil {
		if err := domain.ValidateStatusCategory(*req.Category); err != nil {
			badRequest(w, err)
			return
		}
	}
	st, err := s.Store.UpdateStatus(r.Context(), p.ID, statusID, patch)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a status with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) deleteStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	statusID, ok := pathID(w, r, "statusID")
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	if err := s.Store.DeleteStatus(r.Context(), p.ID, statusID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) reorderStatuses(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		StatusIDs []int64 `json:"status_ids"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Store.ReorderStatuses(r.Context(), p.ID, req.StatusIDs); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setTransitions(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Transitions []domain.Transition `json:"transitions"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Transitions) > domain.MaxStatuses*domain.MaxStatuses {
		problem(w, http.StatusBadRequest, "too many transitions")
		return
	}
	if err := s.Store.SetTransitions(r.Context(), p.ID, req.Transitions); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Boards -------------------------------------------------------------

// loadBoard loads the board named by {boardID} and the project it belongs to.
func (s *Server) loadBoard(w http.ResponseWriter, r *http.Request) (domain.Board, domain.Project, bool) {
	id, ok := pathID(w, r, "boardID")
	if !ok {
		return domain.Board{}, domain.Project{}, false
	}
	b, err := s.Store.GetBoard(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return domain.Board{}, domain.Project{}, false
	}
	return b, domain.Project{ID: b.ProjectID, Key: b.ProjectKey}, true
}

func (s *Server) listBoards(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	boards, err := s.Store.ListBoards(r.Context(), s.OrgID, p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": boards})
}

func (s *Server) createBoard(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := domain.ValidateName("name", req.Name); err != nil {
		badRequest(w, err)
		return
	}
	if req.Type == "" {
		req.Type = domain.BoardKanban
	}
	if req.Type != domain.BoardKanban && req.Type != domain.BoardScrum {
		problem(w, http.StatusBadRequest, "type must be kanban or scrum")
		return
	}
	b, err := s.Store.CreateBoard(r.Context(), s.OrgID, p.ID, strings.TrimSpace(req.Name), req.Type)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a board with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) getBoard(w http.ResponseWriter, r *http.Request) {
	b, _, ok := s.loadBoard(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) renameBoard(w http.ResponseWriter, r *http.Request) {
	b, p, ok := s.loadBoard(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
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
	err := s.Store.RenameBoard(r.Context(), s.OrgID, b.ID, strings.TrimSpace(req.Name))
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a board with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	updated, err := s.Store.GetBoard(r.Context(), s.OrgID, b.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteBoard(w http.ResponseWriter, r *http.Request) {
	b, p, ok := s.loadBoard(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	if err := s.Store.DeleteBoard(r.Context(), s.OrgID, b.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setBoardColumns(w http.ResponseWriter, r *http.Request) {
	b, p, ok := s.loadBoard(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		Columns []struct {
			ID        *int64  `json:"id"`
			Name      string  `json:"name"`
			WIPLimit  *int    `json:"wip_limit"`
			StatusIDs []int64 `json:"status_ids"`
		} `json:"columns"`
	}
	if !decode(w, r, &req) {
		return
	}
	cols := make([]store.ColumnInput, len(req.Columns))
	for i, c := range req.Columns {
		if err := domain.ValidateName("column name", c.Name); err != nil {
			badRequest(w, err)
			return
		}
		cols[i] = store.ColumnInput{ID: c.ID, Name: c.Name, WIPLimit: c.WIPLimit, StatusIDs: c.StatusIDs}
	}
	updated, err := s.Store.SetBoardColumns(r.Context(), s.OrgID, b.ID, cols)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) boardView(w http.ResponseWriter, r *http.Request) {
	b, _, ok := s.loadBoard(w, r)
	if !ok {
		return
	}
	f, err := parseTicketFilter(r.URL.Query(), b.ProjectKey)
	if err != nil {
		badRequest(w, err)
		return
	}
	view, err := s.Store.BoardView(r.Context(), s.OrgID, b.ID, f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// boardBacklog lists the project's tickets whose status is on none of the
// board's columns: the Kanban backlog.
func (s *Server) boardBacklog(w http.ResponseWriter, r *http.Request) {
	b, p, ok := s.loadBoard(w, r)
	if !ok {
		return
	}
	f, err := parseTicketFilter(r.URL.Query(), b.ProjectKey)
	if err != nil {
		badRequest(w, err)
		return
	}
	f.NotOnBoard = b.ID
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
