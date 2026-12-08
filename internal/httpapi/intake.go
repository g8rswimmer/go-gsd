package httpapi

import (
	"crypto/sha256"
	"net/http"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/secrets"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

const (
	intakeTokenPrefix = "gsdi_"
	maxDedupeKeyLen   = 200
)

func hashIntakeToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func (s *Server) listIntakeTokens(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermProjectManage) {
		return
	}
	ts, err := s.Store.ListIntakeTokens(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": ts})
}

func (s *Server) createIntakeToken(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermProjectManage) {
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
	raw, err := secrets.Token(32)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	token := intakeTokenPrefix + raw
	t, err := s.Store.CreateIntakeToken(r.Context(), s.OrgID, p.ID, userFrom(r.Context()).ID, strings.TrimSpace(req.Name), hashIntakeToken(token))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	t.Token = token // shown once; only its hash is kept
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) revokeIntakeToken(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "tokenID")
	if !ok {
		return
	}
	projectID, err := s.Store.IntakeTokenProject(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	key, err := s.Store.ProjectKeyByID(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.authorize(w, r, domain.Project{ID: projectID, Key: key}, auth.PermProjectManage) {
		return
	}
	if err := s.Store.RevokeIntakeToken(r.Context(), s.OrgID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// intakeTicket lets a script create a ticket in the project its token belongs
// to (FR-42). It is public in the sense that it takes no session: the bearer
// token is the credential, and it carries contributor-level rights in one project.
func (s *Server) intakeTicket(w http.ResponseWriter, r *http.Request) {
	ip := s.limits.clientIP(r)
	if s.limits.tokenIP != nil {
		if wait, blocked := s.limits.tokenIP.blocked(ip); blocked {
			tooMany(w, wait, "too many rejected requests from this address")
			return
		}
	}
	reject := func(detail string) {
		if s.limits.tokenIP != nil {
			s.limits.tokenIP.record(ip)
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="gsd-intake"`)
		problem(w, http.StatusUnauthorized, detail)
	}
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found || !strings.HasPrefix(token, intakeTokenPrefix) {
		reject("send an intake token as Authorization: Bearer gsdi_...")
		return
	}
	tokenHash := hashIntakeToken(token)
	orgID, projectID, _, tokenName, err := s.Store.AuthenticateIntake(r.Context(), tokenHash)
	if err != nil {
		reject("that intake token is not valid, or has been revoked")
		return
	}
	if s.limits.intake != nil {
		if wait, ok := s.limits.intake.take(string(tokenHash)); !ok {
			tooMany(w, wait, "this intake token is sending too fast")
			return
		}
	}

	var req struct {
		Title       string            `json:"title"`
		Description string            `json:"description"`
		Type        domain.TicketType `json:"type"`
		Priority    domain.Priority   `json:"priority"`
		Labels      []string          `json:"labels"`
		DueDate     *string           `json:"due_date"`
		Points      *int              `json:"points"`
		Component   string            `json:"component"`
		Assignee    string            `json:"assignee"`
		DedupeKey   string            `json:"dedupe_key"`
		OnDuplicate string            `json:"on_duplicate"`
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
	if !req.Type.Valid() || req.Type == domain.TypeEpic || req.Type == domain.TypeSubtask {
		problem(w, http.StatusBadRequest, "type must be story, task, or bug")
		return
	}
	if !req.Priority.Valid() {
		problem(w, http.StatusBadRequest, "priority must be lowest, low, medium, high, or highest")
		return
	}
	if err := firstErr(domain.ValidateTitle(req.Title), domain.ValidateText("description", req.Description)); err != nil {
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
	if req.DueDate != nil {
		if _, err := domain.ValidateDueDate(*req.DueDate); err != nil {
			badRequest(w, err)
			return
		}
	}
	if len(req.DedupeKey) > maxDedupeKeyLen {
		problem(w, http.StatusBadRequest, "dedupe_key is too long")
		return
	}
	group := false
	switch req.OnDuplicate {
	case "", "skip":
	case "group":
		group = true
	default:
		problem(w, http.StatusBadRequest, "on_duplicate must be skip or group")
		return
	}
	if req.OnDuplicate != "" && req.DedupeKey == "" {
		problem(w, http.StatusBadRequest, "on_duplicate needs a dedupe_key")
		return
	}

	in := store.IntakeInput{
		OrgID: orgID, ProjectID: projectID, TokenName: tokenName, Type: req.Type,
		Title: strings.TrimSpace(req.Title), Description: req.Description, Priority: req.Priority,
		Labels: labels, DueDate: req.DueDate, Points: req.Points, DedupeKey: req.DedupeKey, Group: group,
	}
	if req.Component != "" {
		comps, err := s.Store.ListComponents(r.Context(), projectID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, c := range comps {
			if strings.EqualFold(c.Name, req.Component) {
				id := c.ID
				in.ComponentID = &id
			}
		}
		if in.ComponentID == nil {
			problem(w, http.StatusBadRequest, "this project has no component named "+req.Component)
			return
		}
	}
	if req.Assignee != "" {
		u, err := s.Store.UserByEmail(r.Context(), orgID, domain.NormalizeEmail(req.Assignee))
		if err != nil {
			problem(w, http.StatusBadRequest, "no user has the email "+req.Assignee)
			return
		}
		in.AssigneeID = &u.ID
	}

	res, err := s.Store.IntakeTicket(r.Context(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if res.Duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"ticket": res.Ticket, "duplicate": res.Duplicate, "occurrences": res.Occurrences})
}
