package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// problem writes an RFC 7807 problem response.
func problem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "about:blank",
		"title":  http.StatusText(status),
		"status": status,
		"detail": detail,
	})
}

// fail maps an error from the store (or a validation failure) to a response.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var invalid *store.InvalidError
	var transition *store.TransitionError
	switch {
	case errors.As(err, &transition):
		problem(w, http.StatusConflict, transition.Error())
	case errors.Is(err, store.ErrNotFound):
		problem(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrForbidden):
		problem(w, http.StatusForbidden, "that is not yours to change")
	case errors.Is(err, store.ErrConflict):
		problem(w, http.StatusConflict, "already exists")
	case errors.Is(err, store.ErrPrecondition):
		problem(w, http.StatusPreconditionFailed, "the resource was modified by someone else; reload and retry")
	case errors.As(err, &invalid):
		problem(w, http.StatusBadRequest, invalid.Msg)
	default:
		s.Logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		problem(w, http.StatusInternalServerError, "internal error")
	}
}

// decode reads a JSON body into v, rejecting unknown fields and trailing data.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		problem(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		problem(w, http.StatusBadRequest, "invalid JSON body: unexpected trailing data")
		return false
	}
	return true
}

func badRequest(w http.ResponseWriter, err error) {
	problem(w, http.StatusBadRequest, err.Error())
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil || id <= 0 {
		problem(w, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return id, true
}

// loadProject loads the project named by the {key} URL parameter.
func (s *Server) loadProject(w http.ResponseWriter, r *http.Request) (domain.Project, bool) {
	p, err := s.Store.ProjectByKey(r.Context(), s.OrgID, strings.ToUpper(chi.URLParam(r, "key")))
	if err != nil {
		s.fail(w, r, err)
		return domain.Project{}, false
	}
	return p, true
}

// loadTicketProject parses {ticketKey} and loads its project.
func (s *Server) loadTicketProject(w http.ResponseWriter, r *http.Request) (domain.Project, int64, bool) {
	key, number, err := domain.ParseTicketKey(strings.ToUpper(chi.URLParam(r, "ticketKey")))
	if err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return domain.Project{}, 0, false
	}
	p, err := s.Store.ProjectByKey(r.Context(), s.OrgID, key)
	if err != nil {
		s.fail(w, r, err)
		return domain.Project{}, 0, false
	}
	return p, number, true
}

// projectRole returns the caller's explicit role in p ("" for none).
func (s *Server) projectRole(w http.ResponseWriter, r *http.Request, p domain.Project) (domain.ProjectRole, bool) {
	role, err := s.Store.ProjectRole(r.Context(), p.ID, userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return "", false
	}
	return role, true
}

// authorize checks that the caller may perform perm in p, writing 403 if not.
// Every mutating project handler calls it before touching data.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request, p domain.Project, perm auth.Permission) bool {
	role, ok := s.projectRole(w, r, p)
	if !ok {
		return false
	}
	if !auth.Allowed(userFrom(r.Context()).Role, role, perm) {
		problem(w, http.StatusForbidden, fmt.Sprintf("you do not have permission to do this in project %s", p.Key))
		return false
	}
	return true
}

func etag(t time.Time) string { return `"` + strconv.FormatInt(t.UnixMicro(), 10) + `"` }

// parseIfMatch reads an If-Match header produced by etag. ok is false when the
// header is present but malformed; t is nil when absent.
func parseIfMatch(r *http.Request) (t *time.Time, ok bool) {
	h := strings.TrimSpace(r.Header.Get("If-Match"))
	if h == "" {
		return nil, true
	}
	n, err := strconv.ParseInt(strings.Trim(h, `"`), 10, 64)
	if err != nil {
		return nil, false
	}
	v := time.UnixMicro(n)
	return &v, true
}
