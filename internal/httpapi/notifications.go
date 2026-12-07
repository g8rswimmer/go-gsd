package httpapi

import (
	"net/http"
	"strconv"
	"time"
)

const (
	defaultNotifications = 30
	maxNotifications     = 100
	defaultEscalateDays  = 3
)

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	q := r.URL.Query()
	limit := defaultNotifications
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxNotifications {
			problem(w, http.StatusBadRequest, "limit must be between 1 and "+strconv.Itoa(maxNotifications))
			return
		}
		limit = n
	}
	var before int64
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			problem(w, http.StatusBadRequest, "before must be a notification id")
			return
		}
		before = n
	}
	unreadOnly := q.Get("unread") == "true"
	items, err := s.Store.ListNotifications(r.Context(), u.ID, unreadOnly, before, limit+1)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	resp := map[string]any{}
	if len(items) > limit {
		items = items[:limit]
		resp["next_cursor"] = items[len(items)-1].ID
	}
	unread, err := s.Store.UnreadCount(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	resp["items"], resp["unread"] = items, unread
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) readNotification(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "notificationID")
	if !ok {
		return
	}
	if err := s.Store.MarkNotificationRead(r.Context(), userFrom(r.Context()).ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) readAllNotifications(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.MarkAllNotificationsRead(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"marked": n})
}

// runReminders sends reminders now instead of waiting for the hourly pass. It
// is for org admins, and for demos and tests.
func (s *Server) runReminders(w http.ResponseWriter, r *http.Request) {
	days := s.EscalateAfterDays
	if days <= 0 {
		days = defaultEscalateDays
	}
	res, err := s.Store.RunReminders(r.Context(), s.OrgID, time.Now(), days)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
