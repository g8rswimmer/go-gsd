package httpapi

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// parseTicketFilter reads the ticket filter query parameters shared by the
// ticket list, the board view, and the backlog. projectKey scopes epic=KEY-N.
func parseTicketFilter(q url.Values, projectKey string) (store.TicketFilter, error) {
	f := store.TicketFilter{
		Type:  domain.TicketType(q.Get("type")),
		Label: strings.ToLower(strings.TrimSpace(q.Get("label"))),
		Query: strings.TrimSpace(q.Get("q")),
		Due:   q.Get("due"),
	}
	if f.Type != "" && !f.Type.Valid() {
		return f, fmt.Errorf("invalid type filter")
	}
	if f.Due != "" && !store.DueFilters[f.Due] {
		return f, fmt.Errorf("due must be overdue, today, week, none, or has")
	}
	for name, dst := range map[string]*int64{
		"status_id": &f.StatusID, "assignee_id": &f.AssigneeID, "component_id": &f.ComponentID,
		"team_id": &f.TeamID, "sprint_id": &f.SprintID, "after": &f.After,
	} {
		if v := q.Get(name); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				return f, fmt.Errorf("invalid %s", name)
			}
			*dst = n
		}
	}
	if v := q.Get("epic"); v != "" {
		key, num, err := domain.ParseTicketKey(strings.ToUpper(v))
		if err != nil || key != projectKey {
			return f, fmt.Errorf("epic must be a ticket key in this project, such as %s-1", projectKey)
		}
		f.Epic = num
	}
	if v := q.Get("today"); v != "" {
		d, err := time.Parse("2006-01-02", v)
		if err != nil {
			return f, fmt.Errorf("today must be a date like 2026-12-31")
		}
		f.Today = d
	}
	switch q.Get("resolved") {
	case "":
	case "true":
		t := true
		f.Resolved = &t
	case "false":
		t := false
		f.Resolved = &t
	default:
		return f, fmt.Errorf("resolved must be true or false")
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > 200 {
			return f, fmt.Errorf("limit must be between 1 and 200")
		}
		f.Limit = n
	}
	return f, nil
}
