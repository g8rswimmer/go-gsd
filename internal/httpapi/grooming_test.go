package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

func (c *client) newGrooming(key, name string) domain.GroomingSession {
	c.t.Helper()
	return parse[domain.GroomingSession](c.t, c.must(http.StatusCreated, "POST", "/api/v1/projects/"+key+"/grooming-sessions", map[string]any{"name": name}))
}

func (c *client) grooming(id int64) domain.GroomingDetail {
	c.t.Helper()
	return parse[domain.GroomingDetail](c.t, c.must(http.StatusOK, "GET", fmt.Sprintf("/api/v1/grooming-sessions/%d", id), nil))
}

func groomingKeys(d domain.GroomingDetail) []string {
	ks := []string{}
	for _, t := range d.Tickets {
		ks = append(ks, t.Key)
	}
	return ks
}

func TestGroomingSessionLifecycleAndQueue(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("GRM")
	var keys []string
	for i := 1; i <= 3; i++ {
		keys = append(keys, admin.createTicket("GRM", map[string]any{"type": "story", "title": fmt.Sprintf("Story %d", i), "description": "details"}).Key)
	}

	g := admin.newGrooming("GRM", "Backlog review")
	if g.State != domain.GroomingPlanned || g.Facilitator.ID == 0 || g.TicketCount != 0 {
		t.Fatalf("new session = %+v", g)
	}
	admin.must(http.StatusConflict, "POST", "/api/v1/projects/GRM/grooming-sessions", map[string]any{"name": "backlog REVIEW"})
	admin.must(http.StatusBadRequest, "POST", "/api/v1/projects/GRM/grooming-sessions", map[string]any{"name": " "})

	// An empty session cannot start.
	base := fmt.Sprintf("/api/v1/grooming-sessions/%d", g.ID)
	admin.must(http.StatusBadRequest, "POST", base+"/start", nil)

	// Queue tickets: duplicates are ignored, strangers and foreign keys are rejected.
	admin.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{keys[0], keys[1], keys[0]}})
	admin.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{keys[2]}})
	admin.must(http.StatusBadRequest, "POST", base+"/tickets", map[string]any{"keys": []string{"GRM-999"}})
	admin.must(http.StatusBadRequest, "POST", base+"/tickets", map[string]any{"keys": []string{"OTH-1"}})
	admin.must(http.StatusBadRequest, "POST", base+"/tickets", map[string]any{"keys": []string{}})
	d := admin.grooming(g.ID)
	if got := groomingKeys(d); fmt.Sprint(got) != fmt.Sprint(keys) || d.TicketCount != 3 || d.Tickets[0].Title != "Story 1" || d.Tickets[0].State != domain.QueuePending {
		t.Fatalf("queue = %v, detail %+v", got, d)
	}

	// Reorder and remove.
	admin.must(http.StatusOK, "POST", base+"/tickets/"+keys[2]+"/move", map[string]any{"position": 1})
	if got := groomingKeys(admin.grooming(g.ID)); fmt.Sprint(got) != fmt.Sprint([]string{keys[2], keys[0], keys[1]}) {
		t.Fatalf("after move = %v", got)
	}
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+keys[2]+"/move", map[string]any{"position": 9})
	admin.must(http.StatusNoContent, "DELETE", base+"/tickets/"+keys[1], nil)
	admin.must(http.StatusNotFound, "DELETE", base+"/tickets/"+keys[1], nil)
	d = admin.grooming(g.ID)
	if got := groomingKeys(d); fmt.Sprint(got) != fmt.Sprint([]string{keys[2], keys[0]}) || d.Tickets[1].Position != 2 {
		t.Fatalf("after remove = %v", d.Tickets)
	}

	// Rename, start, close.
	r := parse[domain.GroomingSession](t, admin.must(http.StatusOK, "PATCH", base, map[string]any{"name": "Sprint 5 grooming"}))
	if r.Name != "Sprint 5 grooming" || r.Version <= g.Version {
		t.Fatalf("renamed = %+v", r)
	}
	started := parse[domain.GroomingSession](t, admin.must(http.StatusOK, "POST", base+"/start", nil))
	if started.State != domain.GroomingActive || started.StartedAt == nil {
		t.Fatalf("started = %+v", started)
	}
	admin.must(http.StatusBadRequest, "POST", base+"/start", nil)
	admin.must(http.StatusBadRequest, "DELETE", base, nil)
	admin.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{keys[1]}}) // may join mid-session
	closed := parse[domain.GroomingSession](t, admin.must(http.StatusOK, "POST", base+"/close", nil))
	if closed.State != domain.GroomingClosed || closed.ClosedAt == nil {
		t.Fatalf("closed = %+v", closed)
	}
	admin.must(http.StatusBadRequest, "POST", base+"/tickets", map[string]any{"keys": []string{keys[1]}})
	admin.must(http.StatusBadRequest, "POST", base+"/close", nil)

	list := parse[items[domain.GroomingSession]](t, admin.must(http.StatusOK, "GET", "/api/v1/projects/GRM/grooming-sessions", nil))
	if len(list.Items) != 1 || list.Items[0].ID != g.ID {
		t.Fatalf("list = %+v", list.Items)
	}
	admin.must(http.StatusNoContent, "DELETE", base, nil)
	admin.must(http.StatusNotFound, "GET", base, nil)
}

func TestGroomingPermissions(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("GRP")
	tk := admin.createTicket("GRP", map[string]any{"type": "story", "title": "T"})

	maint := e.login("maint@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	admin.setRole("GRP", maint.User.ID, domain.ProjectMaintainer)
	admin.setRole("GRP", contrib.User.ID, domain.ProjectContributor)

	contrib.must(http.StatusForbidden, "POST", "/api/v1/projects/GRP/grooming-sessions", map[string]any{"name": "No"})
	viewer.must(http.StatusForbidden, "POST", "/api/v1/projects/GRP/grooming-sessions", map[string]any{"name": "No"})
	g := maint.newGrooming("GRP", "Mine")
	base := fmt.Sprintf("/api/v1/grooming-sessions/%d", g.ID)

	// Everyone signed in can look; only maintainers and up change anything.
	for _, c := range []*client{contrib, viewer} {
		c.must(http.StatusOK, "GET", base, nil)
		c.must(http.StatusOK, "GET", "/api/v1/projects/GRP/grooming-sessions", nil)
		c.must(http.StatusForbidden, "PATCH", base, map[string]any{"name": "x"})
		c.must(http.StatusForbidden, "POST", base+"/tickets", map[string]any{"keys": []string{tk.Key}})
		c.must(http.StatusForbidden, "POST", base+"/start", nil)
		c.must(http.StatusForbidden, "DELETE", base, nil)
	}
	maint.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{tk.Key}})
	maint.must(http.StatusOK, "POST", base+"/start", nil)
	e.login("outsider@example.com", domain.RoleMember).must(http.StatusForbidden, "POST", base+"/close", nil)
	maint.must(http.StatusOK, "POST", base+"/close", nil)
}
