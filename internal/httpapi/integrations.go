package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/integration"
	"github.com/g8rswimmer/go-gsd/internal/secrets"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// maxWebhookBody bounds a GitHub delivery; a large push can run to some
// megabytes.
const maxWebhookBody = 5 << 20

// githubWebhook receives GitHub's webhook deliveries. It is public: GitHub
// cannot sign in, so the HMAC signature over the body is the authentication.
func (s *Server) githubWebhook(w http.ResponseWriter, r *http.Request) {
	if s.GitHubSecret == "" {
		problem(w, http.StatusServiceUnavailable, "the GitHub webhook is not configured: set GSD_GITHUB_WEBHOOK_SECRET")
		return
	}
	ip := s.limits.clientIP(r)
	if s.limits.tokenIP != nil {
		if wait, blocked := s.limits.tokenIP.blocked(ip); blocked {
			tooMany(w, wait, "too many rejected deliveries from this address")
			return
		}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		problem(w, http.StatusRequestEntityTooLarge, "the payload is too large")
		return
	}
	if !integration.VerifySignature(s.GitHubSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		if s.limits.tokenIP != nil {
			s.limits.tokenIP.record(ip)
		}
		problem(w, http.StatusUnauthorized, "the signature does not match: check the webhook secret")
		return
	}
	gh := &integration.GitHub{Store: s.Store, OrgID: s.OrgID, Logger: s.Logger}
	res, err := gh.Handle(r.Context(), r.Header.Get("X-GitHub-Event"), body)
	if errors.Is(err, integration.ErrBadPayload) {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	p, number, ok := s.loadTicketProject(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.GetTicket(r.Context(), p.ID, number); err != nil {
		s.fail(w, r, err)
		return
	}
	links, err := s.Store.ListLinks(r.Context(), p.ID, number)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": links})
}

func (s *Server) getGitHubRules(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	rules, err := s.Store.GitHubRules(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "webhook_ready": s.GitHubSecret != ""})
}

func (s *Server) putGitHubRules(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	var req struct {
		OnOpenedStatusID   *int64 `json:"on_opened_status_id"`
		OnMergedStatusID   *int64 `json:"on_merged_status_id"`
		CloseWhenAllMerged bool   `json:"close_when_all_merged"`
		ReopenOnNewPR      bool   `json:"reopen_on_new_pr"`
	}
	if !decode(w, r, &req) {
		return
	}
	rules, err := s.Store.SetGitHubRules(r.Context(), s.OrgID, p.ID, domain.GitHubRules{
		OnOpenedStatusID: req.OnOpenedStatusID, OnMergedStatusID: req.OnMergedStatusID,
		CloseWhenAllMerged: req.CloseWhenAllMerged, ReopenOnNewPR: req.ReopenOnNewPR,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "webhook_ready": s.GitHubSecret != ""})
}

func (s *Server) deleteGitHubRules(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermConfigure) {
		return
	}
	if err := s.Store.ClearGitHubRules(r.Context(), p.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- outbound webhooks ----

const maxURLLen = 2000

// validateWebhookURL accepts only plain http(s) URLs without credentials.
// Where the URL may point is decided when it is called (see worker.NewClient).
func validateWebhookURL(raw string) error {
	if len(raw) > maxURLLen {
		return errors.New("url is too long")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("url must be a full http or https address")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("url must start with http:// or https://")
	}
	if u.User != nil {
		return errors.New("url must not contain a username or password: the signature is how the receiver trusts a delivery")
	}
	return nil
}

func validateWebhookEvents(events []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range events {
		if !contains(domain.WebhookEvents, e) {
			return nil, errors.New("unknown event " + e + "; choose from " + strings.Join(domain.WebhookEvents, ", "))
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// webhookProject loads {webhookID} and authorizes the caller as a project admin.
func (s *Server) webhookProject(w http.ResponseWriter, r *http.Request) (int64, domain.Project, bool) {
	id, ok := pathID(w, r, "webhookID")
	if !ok {
		return 0, domain.Project{}, false
	}
	projectID, err := s.Store.WebhookProject(r.Context(), s.OrgID, id)
	if err != nil {
		s.fail(w, r, err)
		return 0, domain.Project{}, false
	}
	key, err := s.Store.ProjectKeyByID(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return 0, domain.Project{}, false
	}
	p := domain.Project{ID: projectID, Key: key}
	if !s.authorize(w, r, p, auth.PermProjectManage) {
		return 0, domain.Project{}, false
	}
	return id, p, true
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	// Webhook URLs can carry tokens, so unlike most reads this one needs the role.
	if !ok || !s.authorize(w, r, p, auth.PermProjectManage) {
		return
	}
	hooks, err := s.Store.ListWebhooks(r.Context(), p.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hooks, "events": domain.WebhookEvents, "can_encrypt": s.Secrets != nil})
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) {
	p, ok := s.loadProject(w, r)
	if !ok || !s.authorize(w, r, p, auth.PermProjectManage) {
		return
	}
	var req struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := validateWebhookURL(req.URL); err != nil {
		badRequest(w, err)
		return
	}
	events, err := validateWebhookEvents(req.Events)
	if err != nil {
		badRequest(w, err)
		return
	}
	secret, err := secrets.Token(24)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	secret = "whsec_" + secret
	sealed, err := s.Secrets.Seal(secret)
	if errors.Is(err, secrets.ErrNoKey) {
		problem(w, http.StatusServiceUnavailable, "webhook secrets cannot be stored: set GSD_SECRET_KEY (for example the output of: openssl rand -base64 32)")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	e, err := s.Store.CreateWebhook(r.Context(), s.OrgID, p.ID, userFrom(r.Context()).ID, req.URL, events, sealed)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	e.Secret = secret // shown once
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) updateWebhook(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.webhookProject(w, r)
	if !ok {
		return
	}
	var req struct {
		URL    *string   `json:"url"`
		Events *[]string `json:"events"`
		Active *bool     `json:"active"`
	}
	if !decode(w, r, &req) {
		return
	}
	patch := store.WebhookPatch{URL: req.URL, Active: req.Active}
	if req.URL != nil {
		if err := validateWebhookURL(*req.URL); err != nil {
			badRequest(w, err)
			return
		}
	}
	if req.Events != nil {
		events, err := validateWebhookEvents(*req.Events)
		if err != nil {
			badRequest(w, err)
			return
		}
		patch.Events = &events
	}
	e, err := s.Store.UpdateWebhook(r.Context(), s.OrgID, id, patch)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.webhookProject(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteWebhook(r.Context(), s.OrgID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) testWebhook(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.webhookProject(w, r)
	if !ok {
		return
	}
	if err := s.Store.QueueTestDelivery(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func (s *Server) listDeliveries(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.webhookProject(w, r)
	if !ok {
		return
	}
	ds, err := s.Store.ListDeliveries(r.Context(), id, 50)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": ds})
}

func (s *Server) redeliver(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "deliveryID")
	if !ok {
		return
	}
	_, projectID, err := s.Store.DeliveryEndpoint(r.Context(), s.OrgID, id)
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
	if err := s.Store.Redeliver(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}
