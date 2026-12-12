// Package httpapi wires the HTTP router: health endpoints, the versioned
// REST API, and the embedded web UI.
package httpapi

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/secrets"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// Pinger reports whether a dependency (the database) is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps are the server's collaborators.
type Deps struct {
	Logger       *slog.Logger
	Ping         Pinger
	Store        *store.Store
	OrgID        int64 // the single org of this install (MVP)
	Version      string
	Static       fs.FS // built web UI; may be nil
	CookieSecure bool

	// GitHubSecret signs GitHub's webhook deliveries; the GitHub endpoint is
	// off without it. Secrets encrypts the signing secrets of outbound webhooks;
	// they cannot be created without a key. EscalateAfterDays is how long a
	// ticket stays overdue before maintainers hear about it.
	GitHubSecret      string
	Secrets           *secrets.Box
	EscalateAfterDays int

	// Limits is abuse protection; the zero value is none. MetricsToken, when set,
	// serves /metrics to callers presenting it as a bearer token.
	Limits       Limits
	MetricsToken string

	// ReportCacheTTL is how long a report's answer is reused; 0 computes every one afresh.
	ReportCacheTTL time.Duration

	// StreamsDone, when closed, ends every live stream (SSE) so a shutdown does
	// not wait on them. Nil means they end only when their client leaves.
	StreamsDone <-chan struct{}
}

// Server holds the dependencies shared by handlers.
type Server struct {
	Deps
	dummyHash func() string // hash verified for unknown emails to equalize login timing
	limits    *limiters
	writes    atomic.Uint64 // counts successful changes, so cached reports can tell they are stale
	hub       *liveHub      // who is watching each live grooming session and retro
}

// New builds the HTTP handler.
func New(d Deps) http.Handler {
	s := &Server{Deps: d, limits: newLimiters(d.Limits), hub: newLiveHub()}
	var once sync.Once
	var hash string
	s.dummyHash = func() string {
		once.Do(func() { hash, _ = auth.HashPassword("gsd-dummy-password") })
		return hash
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(func(next http.Handler) http.Handler { // so a user's report can be matched to a log line
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Request-Id", middleware.GetReqID(req.Context()))
			next.ServeHTTP(w, req)
		})
	})
	r.Use(middleware.Recoverer)
	r.Use(requestLogger(d.Logger))
	r.Use(securityHeaders(d.CookieSecure))
	prom := newPromMetrics()
	r.Use(prom.instrument)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := d.Ping.Ping(ctx); err != nil {
			d.Logger.Error("readiness check failed", "err", err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	if d.MetricsToken != "" { // off unless the operator sets a token
		r.Get("/metrics", s.metricsHandler(prom))
	}

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(sameOrigin)
		r.Use(s.countWrites)
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			problem(w, http.StatusNotFound, "not found")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			problem(w, http.StatusMethodNotAllowed, "method not allowed")
		})

		r.Get("/version", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"version": d.Version})
		})
		r.Post("/auth/login", s.login)
		// These take no session. GitHub signs its deliveries; scripts present an intake token.
		r.Post("/integrations/github/webhook", s.githubWebhook)
		r.Post("/intake/tickets", s.intakeTicket)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)
			r.Use(s.limitAPI)
			r.Post("/auth/logout", s.logout)
			r.Get("/me", s.me)
			r.Patch("/me", s.updateMe)
			r.Put("/me/password", s.changeMyPassword)

			r.Get("/users", s.listUsers)
			r.With(requireAdmin).Post("/users", s.createUser)
			r.With(requireAdmin).Patch("/users/{userID}", s.updateUser)
			r.With(requireAdmin).Put("/users/{userID}/password", s.setUserPassword)
			r.With(requireAdmin).Post("/users/{userID}/disable", s.disableUser)
			r.With(requireAdmin).Post("/users/{userID}/enable", s.enableUser)

			r.Get("/teams", s.listTeams)
			r.With(requireAdmin).Post("/teams", s.createTeam)
			r.With(requireAdmin).Post("/teams/{teamID}/members", s.addTeamMember)
			r.With(requireAdmin).Delete("/teams/{teamID}/members/{userID}", s.removeTeamMember)

			r.Get("/projects", s.listProjects)
			r.Post("/projects", s.createProject)
			r.Get("/projects/{key}", s.getProject)
			r.Get("/projects/{key}/workflow", s.getWorkflow)
			r.Post("/projects/{key}/workflow/statuses", s.addStatus)
			r.Patch("/projects/{key}/workflow/statuses/{statusID}", s.updateStatus)
			r.Delete("/projects/{key}/workflow/statuses/{statusID}", s.deleteStatus)
			r.Put("/projects/{key}/workflow/order", s.reorderStatuses)
			r.Put("/projects/{key}/workflow/transitions", s.setTransitions)
			r.Get("/projects/{key}/members", s.listProjectMembers)
			r.Put("/projects/{key}/members/{userID}", s.setProjectMember)
			r.Delete("/projects/{key}/members/{userID}", s.removeProjectMember)
			r.Get("/projects/{key}/tickets", s.listTickets)
			r.Post("/projects/{key}/tickets", s.createTicket)

			r.Get("/projects/{key}/boards", s.listBoards)
			r.Post("/projects/{key}/boards", s.createBoard)
			r.Get("/boards/{boardID}", s.getBoard)
			r.Patch("/boards/{boardID}", s.renameBoard)
			r.Delete("/boards/{boardID}", s.deleteBoard)
			r.Put("/boards/{boardID}/columns", s.setBoardColumns)
			r.Get("/boards/{boardID}/view", s.boardView)
			r.Get("/boards/{boardID}/backlog", s.boardBacklog)

			r.Get("/projects/{key}/sprints", s.listSprints)
			r.Get("/projects/{key}/grooming-sessions", s.listGroomingSessions)
			r.Post("/projects/{key}/grooming-sessions", s.createGroomingSession)
			r.Get("/projects/{key}/retros", s.listRetros)
			r.Get("/projects/{key}/retro-trends", s.retroTrends)
			r.Post("/sprints/{sprintID}/retro", s.createRetro)
			r.Get("/sprints/{sprintID}/retro", s.sprintRetro)
			r.Get("/retros/{retroID}", s.getRetro)
			r.Delete("/retros/{retroID}", s.deleteRetro)
			r.Put("/retros/{retroID}/goal", s.setRetroGoal)
			r.Get("/retros/{retroID}/board", s.retroBoard)
			r.Get("/retros/{retroID}/earlier-cards", s.retroEarlierCards)
			r.Post("/retros/{retroID}/cards", s.addRetroCard)
			r.Patch("/retros/{retroID}/cards/{cardID}", s.editRetroCard)
			r.Delete("/retros/{retroID}/cards/{cardID}", s.deleteRetroCard)
			r.Put("/retros/{retroID}/cards/{cardID}/repeat", s.setRetroCardRepeat)
			r.Post("/retros/{retroID}/cards/{cardID}/merge", s.mergeRetroCard)
			r.Post("/retros/{retroID}/reveal", s.revealRetro)
			r.Put("/retros/{retroID}/votes/{cardID}", s.setRetroDots)
			r.Put("/retros/{retroID}/pulse", s.setRetroPulse)
			r.Get("/retros/{retroID}/actions", s.listRetroActions)
			r.Post("/retros/{retroID}/actions", s.addRetroAction)
			r.Delete("/retros/{retroID}/actions/{ticketKey}", s.removeRetroAction)
			r.Get("/retros/{retroID}/previous-actions", s.previousRetroActions)
			r.Post("/retros/{retroID}/close", s.closeRetro)
			r.Get("/retros/{retroID}/data", s.retroData)
			r.Get("/projects/{key}/retro-settings", s.getRetroSettings)
			r.Put("/projects/{key}/retro-settings", s.putRetroSettings)
			r.Get("/grooming-sessions/{sessionID}", s.getGroomingSession)
			r.Get("/grooming-sessions/{sessionID}/events", s.groomingEvents)
			r.Get("/retros/{retroID}/events", s.retroEvents)
			r.Patch("/grooming-sessions/{sessionID}", s.updateGroomingSession)
			r.Delete("/grooming-sessions/{sessionID}", s.deleteGroomingSession)
			r.Post("/grooming-sessions/{sessionID}/start", s.startGroomingSession)
			r.Post("/grooming-sessions/{sessionID}/close", s.closeGroomingSession)
			r.Post("/grooming-sessions/{sessionID}/tickets", s.addGroomingTickets)
			r.Delete("/grooming-sessions/{sessionID}/tickets/{ticketKey}", s.removeGroomingTicket)
			r.Post("/grooming-sessions/{sessionID}/tickets/{ticketKey}/move", s.moveGroomingTicket)
			r.Post("/grooming-sessions/{sessionID}/tickets/{ticketKey}/open", s.openGroomingTicket)
			r.Put("/grooming-sessions/{sessionID}/tickets/{ticketKey}/vote", s.voteGrooming)
			r.Post("/grooming-sessions/{sessionID}/tickets/{ticketKey}/reveal", s.revealGrooming)
			r.Post("/grooming-sessions/{sessionID}/tickets/{ticketKey}/revote", s.revoteGrooming)
			r.Post("/grooming-sessions/{sessionID}/tickets/{ticketKey}/accept", s.acceptGrooming)
			r.Post("/grooming-sessions/{sessionID}/tickets/{ticketKey}/skip", s.skipGrooming)
			r.Post("/projects/{key}/sprints", s.createSprint)
			r.Get("/projects/{key}/epics", s.listEpics)
			r.Get("/sprints/{sprintID}", s.getSprint)
			r.Patch("/sprints/{sprintID}", s.updateSprint)
			r.Delete("/sprints/{sprintID}", s.deleteSprint)
			r.Post("/sprints/{sprintID}/start", s.startSprint)
			r.Post("/sprints/{sprintID}/complete", s.completeSprint)
			r.Get("/boards/{boardID}/planning", s.planning)
			r.Put("/boards/{boardID}/cycle-time-statuses", s.setCycleStatuses)
			reports := newReportCache(d.ReportCacheTTL, s.writes.Load).wrap
			for name, h := range s.reportRoutes() {
				r.Method(http.MethodGet, "/metrics/"+name, reports(h))
			}
			r.Method(http.MethodGet, "/metrics/completion-rate", reports(http.HandlerFunc(s.completionRate)))
			r.Method(http.MethodGet, "/metrics/deferrals", reports(http.HandlerFunc(s.deferrals)))
			r.Method(http.MethodGet, "/metrics/velocity", reports(http.HandlerFunc(s.velocity)))
			r.Get("/sprints/{sprintID}/progress", s.sprintProgress)
			r.Get("/sprints/{sprintID}/report", s.sprintReport)
			r.Get("/tickets/{ticketKey}/epic-report", s.epicReport)
			r.Get("/tickets/{ticketKey}/links", s.listLinks)

			r.Get("/projects/{key}/integrations/github", s.getGitHubRules)
			r.Put("/projects/{key}/integrations/github", s.putGitHubRules)
			r.Delete("/projects/{key}/integrations/github", s.deleteGitHubRules)
			r.Get("/projects/{key}/webhooks", s.listWebhooks)
			r.Post("/projects/{key}/webhooks", s.createWebhook)
			r.Patch("/webhooks/{webhookID}", s.updateWebhook)
			r.Delete("/webhooks/{webhookID}", s.deleteWebhook)
			r.Post("/webhooks/{webhookID}/test", s.testWebhook)
			r.Get("/webhooks/{webhookID}/deliveries", s.listDeliveries)
			r.Post("/webhook-deliveries/{deliveryID}/redeliver", s.redeliver)
			r.Get("/projects/{key}/intake-tokens", s.listIntakeTokens)
			r.Post("/projects/{key}/intake-tokens", s.createIntakeToken)
			r.Delete("/intake-tokens/{tokenID}", s.revokeIntakeToken)

			r.Get("/notifications", s.listNotifications)
			r.Post("/notifications/read-all", s.readAllNotifications)
			r.Post("/notifications/{notificationID}/read", s.readNotification)
			r.With(requireAdmin).Post("/reminders/run", s.runReminders)

			r.Get("/projects/{key}/components", s.listComponents)
			r.Post("/projects/{key}/components", s.createComponent)
			r.Patch("/components/{componentID}", s.updateComponent)
			r.Delete("/components/{componentID}", s.deleteComponent)

			r.Get("/projects/{key}/templates", s.listTemplates)
			r.Put("/projects/{key}/templates/{type}", s.setTemplate)
			r.Delete("/projects/{key}/templates/{type}", s.deleteTemplate)

			r.Get("/projects/{key}/filters", s.listFilters)
			r.Post("/projects/{key}/filters", s.createFilter)
			r.Delete("/filters/{filterID}", s.deleteFilter)

			r.Get("/tickets/{ticketKey}", s.getTicket)
			r.Patch("/tickets/{ticketKey}", s.updateTicket)
			r.Delete("/tickets/{ticketKey}", s.deleteTicket)
			r.Post("/tickets/{ticketKey}/transition", s.transitionTicket)
			r.Post("/tickets/{ticketKey}/rank", s.rankTicket)
			r.Post("/tickets/{ticketKey}/checklist", s.addChecklistItem)
			r.Patch("/tickets/{ticketKey}/checklist/{itemID}", s.updateChecklistItem)
			r.Delete("/tickets/{ticketKey}/checklist/{itemID}", s.deleteChecklistItem)
			r.Get("/tickets/{ticketKey}/comments", s.listComments)
			r.Post("/tickets/{ticketKey}/comments", s.addComment)
			r.Get("/tickets/{ticketKey}/history", s.listHistory)
		})
	})

	if d.Static != nil {
		r.NotFound(spaHandler(d.Static))
	}
	return r
}

// spaHandler serves files from static, falling back to index.html so client-side
// routes resolve. Unknown /api paths never reach it.
func spaHandler(static fs.FS) http.HandlerFunc {
	files := http.FileServerFS(static)
	return func(w http.ResponseWriter, req *http.Request) {
		name := strings.TrimPrefix(path.Clean(req.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(static, name); err != nil {
			if _, err := fs.Stat(static, "index.html"); err != nil {
				http.NotFound(w, req)
				return
			}
			req.URL.Path = "/"
			name = "index.html"
		}
		// Built assets carry a hash of their content in the name, so they can be kept forever;
		// the page that names them must be fetched afresh to see a new version.
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, req)
	}
}

func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
			start := time.Now()
			next.ServeHTTP(ww, req)
			logger.Info("request",
				"method", req.Method,
				"path", req.URL.Path,
				"status", ww.Status(),
				"duration", time.Since(start),
				"request_id", middleware.GetReqID(req.Context()),
			)
		})
	}
}

// securityHeaders sets the headers that keep the browser from doing things the
// app never asks for: framing the page, sniffing types, or loading scripts and
// styles from anywhere but this server. HSTS is sent only when the install says
// it is served over HTTPS.
func securityHeaders(https bool) func(http.Handler) http.Handler {
	const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
		"connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "same-origin")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			if https {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			if strings.HasPrefix(r.URL.Path, "/api/") {
				h.Set("Cache-Control", "no-store") // API answers are per person and never reusable
			}
			next.ServeHTTP(w, r)
		})
	}
}

// countWrites notes every API change that succeeded.
func (s *Server) countWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if st := ww.Status(); st == 0 || st < 400 {
			s.writes.Add(1)
		}
	})
}
