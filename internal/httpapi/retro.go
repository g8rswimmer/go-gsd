package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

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
// retroTrends reads the project's retros together: follow-through on actions,
// the pulse, say/do and carry-over, and the themes that keep coming back.
func (s *Server) retroTrends(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	d, err := s.Store.RetroTrends(r.Context(), s.OrgID, p.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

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
	s.hub.publish(liveRetro, t.ID)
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
	s.hub.publish(liveRetro, t.ID) // watchers refetch, find it gone, and say so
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

// sendRetroBoard answers with the retro's cards as the caller may see them,
// plus who is watching it live.
func (s *Server) sendRetroBoard(w http.ResponseWriter, r *http.Request, id int64) {
	b, err := s.Store.RetroBoard(r.Context(), s.OrgID, id, userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	b.Viewers = s.hub.viewers(liveRetro, id)
	writeJSON(w, http.StatusOK, b)
}

// boardChanged tells everyone watching the retro that something changed, then
// answers the caller with their board. Call it only after a change has been saved.
func (s *Server) boardChanged(w http.ResponseWriter, r *http.Request, id int64) {
	s.hub.publish(liveRetro, id)
	s.sendRetroBoard(w, r, id)
}

// retroBoard is the Write and Discuss steps: the caller's view of the cards and pulse.
func (s *Server) retroBoard(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.loadRetro(w, r)
	if !ok {
		return
	}
	s.sendRetroBoard(w, r, t.ID)
}

// retroEarlierCards lists the cards of earlier retros a card could be a repeat of.
func (s *Server) retroEarlierCards(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.loadRetro(w, r)
	if !ok {
		return
	}
	cards, err := s.Store.EarlierRetroCards(r.Context(), s.OrgID, t.ID, r.URL.Query().Get("column"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": cards})
}

// retroWrite loads the retro and checks the caller may write in it (a contributor).
func (s *Server) retroWrite(w http.ResponseWriter, r *http.Request) (domain.Retro, domain.Project, bool) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermTicketWrite) {
		return t, p, false
	}
	return t, p, true
}

// retroManager reports whether the caller facilitates retros in the project.
func (s *Server) retroManager(w http.ResponseWriter, r *http.Request, p domain.Project) (manage, ok bool) {
	role, ok := s.projectRole(w, r, p)
	if !ok {
		return false, false
	}
	return auth.Allowed(userFrom(r.Context()).Role, role, auth.PermRetroManage), true
}

func (s *Server) addRetroCard(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.retroWrite(w, r)
	if !ok {
		return
	}
	var req struct {
		Column string `json:"column"`
		Body   string `json:"body"`
	}
	if !decode(w, r, &req) {
		return
	}
	if _, err := s.Store.AddRetroCard(r.Context(), s.OrgID, t.ID, userFrom(r.Context()).ID, req.Column, req.Body); err != nil {
		s.fail(w, r, err)
		return
	}
	s.boardChanged(w, r, t.ID)
}

// retroCardAction runs a change to one card, then answers with the caller's board.
func (s *Server) retroCardAction(w http.ResponseWriter, r *http.Request, do func(t domain.Retro, cardID int64, manage bool) error) {
	t, p, ok := s.retroWrite(w, r)
	if !ok {
		return
	}
	cardID, ok := pathID(w, r, "cardID")
	if !ok {
		return
	}
	manage, ok := s.retroManager(w, r, p)
	if !ok {
		return
	}
	if err := do(t, cardID, manage); err != nil {
		s.fail(w, r, err)
		return
	}
	s.boardChanged(w, r, t.ID)
}

func (s *Server) editRetroCard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &req) {
		return
	}
	s.retroCardAction(w, r, func(t domain.Retro, cardID int64, _ bool) error {
		return s.Store.EditRetroCard(r.Context(), s.OrgID, t.ID, cardID, userFrom(r.Context()).ID, req.Body)
	})
}

func (s *Server) deleteRetroCard(w http.ResponseWriter, r *http.Request) {
	s.retroCardAction(w, r, func(t domain.Retro, cardID int64, manage bool) error {
		return s.Store.DeleteRetroCard(r.Context(), s.OrgID, t.ID, cardID, userFrom(r.Context()).ID, manage)
	})
}

// setRetroCardRepeat marks a card as a repeat of an earlier one: {"repeat_of": cardID|null}.
func (s *Server) setRetroCardRepeat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RepeatOf *int64 `json:"repeat_of"`
	}
	if !decode(w, r, &req) {
		return
	}
	s.retroCardAction(w, r, func(t domain.Retro, cardID int64, manage bool) error {
		return s.Store.SetRetroCardRepeat(r.Context(), s.OrgID, t.ID, cardID, userFrom(r.Context()).ID, manage, req.RepeatOf)
	})
}

func (s *Server) revealRetro(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	if err := s.Store.RevealRetro(r.Context(), s.OrgID, t.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.boardChanged(w, r, t.ID)
}

// mergeRetroCard groups a card under another, or splits it off: {"into": cardID|null}.
func (s *Server) mergeRetroCard(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	cardID, ok := pathID(w, r, "cardID")
	if !ok {
		return
	}
	var req struct {
		Into *int64 `json:"into"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Store.MergeRetroCard(r.Context(), s.OrgID, t.ID, cardID, req.Into); err != nil {
		s.fail(w, r, err)
		return
	}
	s.boardChanged(w, r, t.ID)
}

// setRetroDots sets the caller's dots on a card: {"dots": n}; zero takes them off.
func (s *Server) setRetroDots(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dots int `json:"dots"`
	}
	if !decode(w, r, &req) {
		return
	}
	s.retroCardAction(w, r, func(t domain.Retro, cardID int64, _ bool) error {
		return s.Store.SetRetroDots(r.Context(), s.OrgID, t.ID, cardID, userFrom(r.Context()).ID, req.Dots)
	})
}

// setRetroPulse records the caller's team health score: {"score": 1..5|null}.
func (s *Server) setRetroPulse(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.retroWrite(w, r)
	if !ok {
		return
	}
	var req struct {
		Score *int `json:"score"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Store.SetRetroPulse(r.Context(), s.OrgID, t.ID, userFrom(r.Context()).ID, req.Score); err != nil {
		s.fail(w, r, err)
		return
	}
	s.boardChanged(w, r, t.ID)
}

// sendRetroActions answers with the retro's actions as they stand today.
func (s *Server) sendRetroActions(w http.ResponseWriter, r *http.Request, id int64, status int) {
	items, err := s.Store.RetroActions(r.Context(), s.OrgID, id, time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, map[string]any{"items": items, "recommended": domain.RecommendedActions})
}

func (s *Server) listRetroActions(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.loadRetro(w, r)
	if !ok {
		return
	}
	s.sendRetroActions(w, r, t.ID, http.StatusOK)
}

// previousRetroActions is the review at the start of a retro.
func (s *Server) previousRetroActions(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.loadRetro(w, r)
	if !ok {
		return
	}
	prev, err := s.Store.PreviousRetroActions(r.Context(), s.OrgID, t.ID, time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, prev)
}

// addRetroAction creates an action item as a ticket and links it to the retro.
func (s *Server) addRetroAction(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	var req struct {
		Title       string            `json:"title"`
		Description string            `json:"description"`
		Type        domain.TicketType `json:"type"`
		AssigneeID  *int64            `json:"assignee_id"`
		DueDate     *string           `json:"due_date"`
		CardID      *int64            `json:"card_id"`
		NextSprint  bool              `json:"next_sprint"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.AssigneeID == nil {
		problem(w, http.StatusBadRequest, "an action needs someone to own it: assignee_id is required")
		return
	}
	if req.Type == "" {
		req.Type = domain.TypeTask
	}
	if req.Type != domain.TypeTask && req.Type != domain.TypeBug && req.Type != domain.TypeStory {
		problem(w, http.StatusBadRequest, "type must be task, bug, or story")
		return
	}
	if err := firstErr(domain.ValidateTitle(req.Title), domain.ValidateText("description", req.Description)); err != nil {
		badRequest(w, err)
		return
	}
	if req.DueDate != nil {
		if _, err := domain.ValidateDueDate(*req.DueDate); err != nil {
			badRequest(w, err)
			return
		}
	}
	err := s.Store.AddRetroAction(r.Context(), s.OrgID, t.ID, store.RetroActionInput{
		ActorID: userFrom(r.Context()).ID, Title: strings.TrimSpace(req.Title), Description: req.Description, Type: req.Type,
		AssigneeID: *req.AssigneeID, DueDate: req.DueDate, CardID: req.CardID, NextSprint: req.NextSprint,
	}, time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.hub.publish(liveRetro, t.ID)
	s.sendRetroActions(w, r, t.ID, http.StatusCreated)
}

// removeRetroAction unlinks an action from the retro; its ticket is kept.
func (s *Server) removeRetroAction(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	n, ok := groomingTicketNumber(w, p, chi.URLParam(r, "ticketKey"))
	if !ok {
		return
	}
	if err := s.Store.RemoveRetroAction(r.Context(), s.OrgID, t.ID, p.ID, n); err != nil {
		s.fail(w, r, err)
		return
	}
	s.hub.publish(liveRetro, t.ID)
	s.sendRetroActions(w, r, t.ID, http.StatusOK)
}

// closeRetro freezes the retro's sprint data and makes it read-only.
func (s *Server) closeRetro(w http.ResponseWriter, r *http.Request) {
	t, p, ok := s.loadRetro(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermRetroManage) {
		return
	}
	if err := s.Store.CloseRetro(r.Context(), s.OrgID, t.ID, time.Now().UTC()); err != nil {
		s.fail(w, r, err)
		return
	}
	closed, _, err := s.Store.GetRetro(r.Context(), s.OrgID, t.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.hub.publish(liveRetro, t.ID)
	writeJSON(w, http.StatusOK, closed)
}
