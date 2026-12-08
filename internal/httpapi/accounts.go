package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/auth"
	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

const sessionTTL = 7 * 24 * time.Hour

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	email := domain.NormalizeEmail(req.Email)
	ip := s.limits.clientIP(r)
	if s.limits.loginIP != nil {
		// A person who is locked out gets the same answer whether or not the password was right.
		if wait, blocked := s.limits.loginIP.blocked(ip); blocked {
			tooMany(w, wait, "too many failed sign-ins from this address")
			return
		}
		if wait, blocked := s.limits.loginEmail.blocked(email); blocked {
			tooMany(w, wait, "too many failed sign-ins for this account")
			return
		}
	}
	refuse := func() {
		if s.limits.loginIP != nil {
			s.limits.loginIP.record(ip)
			s.limits.loginEmail.record(email)
		}
		problem(w, http.StatusUnauthorized, "invalid email or password")
	}
	user, hash, err := s.Store.UserForLogin(r.Context(), s.OrgID, email)
	switch {
	case isNotFound(err):
		// Verify against a dummy hash so unknown emails cost the same as wrong passwords.
		auth.VerifyPassword(req.Password, s.dummyHash())
		refuse()
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	if !auth.VerifyPassword(req.Password, hash) {
		refuse()
		return
	}
	if s.limits.loginEmail != nil {
		s.limits.loginEmail.reset(email)
	}

	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	expires := time.Now().Add(sessionTTL)
	if err := s.Store.CreateSession(r.Context(), user.ID, tokenHash, expires); err != nil {
		s.fail(w, r, err)
		return
	}
	// Opportunistic cleanup keeps the sessions table small without a background job.
	if err := s.Store.DeleteExpiredSessions(r.Context()); err != nil {
		s.Logger.Warn("expired session cleanup failed", "err", err)
	}
	s.setSessionCookie(w, token, expires)
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Store.DeleteSession(r.Context(), auth.HashSessionToken(c.Value)); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.setSessionCookie(w, "", time.Unix(0, 0))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, userFrom(r.Context()))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	// Only an administrator can see disabled accounts; everyone else gets the
	// people who can still be assigned work.
	all := r.URL.Query().Get("include_disabled") == "true" && userFrom(r.Context()).Role == domain.RoleAdmin
	users, err := s.Store.ListUsers(r.Context(), s.OrgID, all)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string      `json:"email"`
		Name     string      `json:"name"`
		Password string      `json:"password"`
		Role     domain.Role `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	email := domain.NormalizeEmail(req.Email)
	if !domain.ValidEmail(email) {
		problem(w, http.StatusBadRequest, "a valid email is required")
		return
	}
	if err := domain.ValidateName("name", req.Name); err != nil {
		badRequest(w, err)
		return
	}
	if err := auth.ValidatePassword(req.Password, domain.MinPasswordLn); err != nil {
		badRequest(w, err)
		return
	}
	if req.Role == "" {
		req.Role = domain.RoleMember
	}
	if req.Role != domain.RoleAdmin && req.Role != domain.RoleMember {
		problem(w, http.StatusBadRequest, "role must be admin or member")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	u, err := s.Store.CreateUser(r.Context(), s.OrgID, email, req.Name, hash, req.Role)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a user with that email already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	var req struct {
		Name  *string      `json:"name"`
		Email *string      `json:"email"`
		Role  *domain.Role `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	var c store.UserChange
	if req.Name != nil {
		if err := domain.ValidateName("name", *req.Name); err != nil {
			badRequest(w, err)
			return
		}
		n := strings.TrimSpace(*req.Name)
		c.Name = &n
	}
	if req.Email != nil {
		e := domain.NormalizeEmail(*req.Email)
		if !domain.ValidEmail(e) {
			problem(w, http.StatusBadRequest, "a valid email is required")
			return
		}
		c.Email = &e
	}
	if req.Role != nil {
		if *req.Role != domain.RoleAdmin && *req.Role != domain.RoleMember {
			problem(w, http.StatusBadRequest, "role must be admin or member")
			return
		}
		c.Role = req.Role
	}
	u, err := s.Store.UpdateUser(r.Context(), s.OrgID, id, c)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a user with that email already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Logger.Info("user updated", "by", userFrom(r.Context()).ID, "user", id)
	writeJSON(w, http.StatusOK, u)
}

// setUserPassword is an administrator resetting someone's password. It ends
// that person's sessions, so a reset also locks out whoever had the old one.
func (s *Server) setUserPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := auth.ValidatePassword(req.Password, domain.MinPasswordLn); err != nil {
		badRequest(w, err)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// An administrator resetting their own password keeps the session they are using.
	var keep []byte
	if id == userFrom(r.Context()).ID {
		keep = s.sessionHash(r)
	}
	if err := s.Store.SetPassword(r.Context(), s.OrgID, id, hash, keep); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Logger.Info("password reset", "by", userFrom(r.Context()).ID, "user", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) disableUser(w http.ResponseWriter, r *http.Request) { s.setDisabled(w, r, true) }
func (s *Server) enableUser(w http.ResponseWriter, r *http.Request)  { s.setDisabled(w, r, false) }

func (s *Server) setDisabled(w http.ResponseWriter, r *http.Request, disabled bool) {
	id, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	if disabled && id == userFrom(r.Context()).ID {
		problem(w, http.StatusBadRequest, "you cannot disable your own account")
		return
	}
	u, err := s.Store.SetDisabled(r.Context(), s.OrgID, id, disabled)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Logger.Info("user disabled state changed", "by", userFrom(r.Context()).ID, "user", id, "disabled", disabled)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) sessionHash(r *http.Request) []byte {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return nil
	}
	return auth.HashSessionToken(c.Value)
}

// updateMe lets anyone change their own display name.
func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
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
	name := strings.TrimSpace(req.Name)
	u, err := s.Store.UpdateUser(r.Context(), s.OrgID, userFrom(r.Context()).ID, store.UserChange{Name: &name})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// changeMyPassword needs the current password, and ends every other session so
// a stolen cookie does not survive a password change.
func (s *Server) changeMyPassword(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r.Context())
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !decode(w, r, &req) {
		return
	}
	hash, err := s.Store.PasswordHash(r.Context(), me.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !auth.VerifyPassword(req.Current, hash) {
		problem(w, http.StatusForbidden, "the current password is not correct")
		return
	}
	if err := auth.ValidatePassword(req.New, domain.MinPasswordLn); err != nil {
		badRequest(w, err)
		return
	}
	newHash, err := auth.HashPassword(req.New)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.SetPassword(r.Context(), s.OrgID, me.ID, newHash, s.sessionHash(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTeams(w http.ResponseWriter, r *http.Request) {
	teams, err := s.Store.ListTeams(r.Context(), s.OrgID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": teams})
}

func (s *Server) createTeam(w http.ResponseWriter, r *http.Request) {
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
	t, err := s.Store.CreateTeam(r.Context(), s.OrgID, req.Name)
	if errors.Is(err, store.ErrConflict) {
		problem(w, http.StatusConflict, "a team with that name already exists")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) addTeamMember(w http.ResponseWriter, r *http.Request) {
	teamID, ok := pathID(w, r, "teamID")
	if !ok {
		return
	}
	var req struct {
		UserID int64 `json:"user_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.Store.AddTeamMember(r.Context(), s.OrgID, teamID, req.UserID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeTeamMember(w http.ResponseWriter, r *http.Request) {
	teamID, ok := pathID(w, r, "teamID")
	if !ok {
		return
	}
	userID, ok := pathID(w, r, "userID")
	if !ok {
		return
	}
	if err := s.Store.RemoveTeamMember(r.Context(), s.OrgID, teamID, userID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
