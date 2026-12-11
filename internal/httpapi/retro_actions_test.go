package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

type actionList struct {
	Items       []domain.RetroAction `json:"items"`
	Recommended int                  `json:"recommended"`
}

func (c *client) addAction(retroID int64, body map[string]any) actionList {
	c.t.Helper()
	return parse[actionList](c.t, c.must(http.StatusCreated, "POST", retroPath(retroID, "/actions"), body))
}

func (c *client) actions(retroID int64) actionList {
	c.t.Helper()
	return parse[actionList](c.t, c.must(http.StatusOK, "GET", retroPath(retroID, "/actions"), nil))
}

func (c *client) ticket(key string) domain.Ticket {
	c.t.Helper()
	return parse[domain.Ticket](c.t, c.must(http.StatusOK, "GET", "/api/v1/tickets/"+key, nil))
}

// An action is an ordinary ticket: assigned, due, labelled, linked to its card, optionally in the next
// sprint, and picked up by the reminders. More than the recommended three is allowed.
func TestRetroActionsAreTickets(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("ACT")
	maint := e.login("maint@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	admin.setRole("ACT", maint.User.ID, domain.ProjectMaintainer)
	admin.setRole("ACT", contrib.User.ID, domain.ProjectContributor)

	s1 := admin.newSprint("ACT", "Sprint one")
	admin.startSprint(s1.ID, inDays(7))
	r := maint.newRetro(s1.ID)
	card := contrib.card(r.ID, "stop", "Too many status meetings")

	post := func(c *client, want int, body map[string]any) {
		c.must(want, "POST", retroPath(r.ID, "/actions"), body)
	}
	// Only the facilitator creates actions, each needs an owner, and a card must be revealed first.
	post(contrib, http.StatusForbidden, map[string]any{"title": "Cut meetings", "assignee_id": contrib.User.ID})
	post(viewer, http.StatusForbidden, map[string]any{"title": "Cut meetings", "assignee_id": contrib.User.ID})
	post(maint, http.StatusBadRequest, map[string]any{"title": "Cut meetings"})
	post(maint, http.StatusBadRequest, map[string]any{"title": "", "assignee_id": contrib.User.ID})
	post(maint, http.StatusBadRequest, map[string]any{"title": "x", "assignee_id": contrib.User.ID, "type": "epic"})
	post(maint, http.StatusBadRequest, map[string]any{"title": "x", "assignee_id": contrib.User.ID, "due_date": "soon"})
	post(maint, http.StatusBadRequest, map[string]any{"title": "x", "assignee_id": contrib.User.ID, "card_id": card})
	maint.must(http.StatusOK, "POST", retroPath(r.ID, "/reveal"), nil)
	post(maint, http.StatusBadRequest, map[string]any{"title": "x", "assignee_id": contrib.User.ID, "card_id": 999999})
	post(maint, http.StatusBadRequest, map[string]any{"title": "x", "assignee_id": contrib.User.ID, "next_sprint": true}) // no planned sprint yet

	// From a card, with the default due date (today plus the project's 14 days).
	list := maint.addAction(r.ID, map[string]any{"title": "Cut meetings to two a week", "assignee_id": contrib.User.ID, "card_id": card})
	if len(list.Items) != 1 || list.Recommended != domain.RecommendedActions {
		t.Fatalf("after one action: %+v", list)
	}
	a := list.Items[0]
	if a.State != domain.ActionOpen || a.Assignee == nil || a.Assignee.ID != contrib.User.ID || a.DueDate == nil || *a.DueDate != inDays(14) ||
		a.FromCard == nil || *a.FromCard != "Too many status meetings" || a.RetroID != r.ID || a.RetroSprint != "Sprint one" {
		t.Fatalf("action = %+v", a)
	}
	tk := contrib.ticket(a.Key)
	if tk.Type != domain.TypeTask || tk.Reporter.ID != maint.User.ID || tk.DueDate == nil || *tk.DueDate != inDays(14) ||
		!strings.Contains(tk.Description, "Too many status meetings") || !strings.Contains(tk.Description, "Sprint one") {
		t.Fatalf("action ticket = %+v", tk)
	}
	hasLabel := false
	for _, l := range tk.Labels {
		hasLabel = hasLabel || l == domain.RetroActionLabel
	}
	if !hasLabel {
		t.Fatalf("labels = %v, want retro", tk.Labels)
	}

	// The project's due-in-days setting applies; an explicit date wins; the next planned sprint takes it.
	admin.must(http.StatusOK, "PUT", "/api/v1/projects/ACT/retro-settings", map[string]any{"action_due_days": 5})
	admin.newSprint("ACT", "Sprint two")
	list = maint.addAction(r.ID, map[string]any{"title": "Write the deploy runbook", "assignee_id": maint.User.ID, "next_sprint": true, "type": "story"})
	b := list.Items[1]
	if b.DueDate == nil || *b.DueDate != inDays(5) || b.Sprint == nil || *b.Sprint != "Sprint two" {
		t.Fatalf("second action = %+v", b)
	}
	if tk := maint.ticket(b.Key); tk.Type != domain.TypeStory || tk.Sprint == nil || tk.Sprint.Name != "Sprint two" {
		t.Fatalf("second ticket = %+v", tk)
	}
	list = maint.addAction(r.ID, map[string]any{"title": "Fix flaky login test", "assignee_id": contrib.User.ID, "due_date": inDays(-10)})
	overdue := list.Items[2]
	if overdue.State != domain.ActionOverdue {
		t.Fatalf("past-due action state = %s", overdue.State)
	}
	// A fourth action is more than the recommended three; it is allowed.
	if list = maint.addAction(r.ID, map[string]any{"title": "Pair on reviews", "assignee_id": contrib.User.ID}); len(list.Items) != 4 {
		t.Fatalf("%d actions, want 4", len(list.Items))
	}
	if got := viewer.actions(r.ID); len(got.Items) != 4 {
		t.Fatalf("a viewer sees %d actions", len(got.Items))
	}

	// They are on the backlog like any ticket, and the reminders reach their owners.
	byLabel := parse[items[domain.Ticket]](t, viewer.must(http.StatusOK, "GET", "/api/v1/projects/ACT/tickets?label=retro", nil))
	if len(byLabel.Items) != 4 {
		t.Fatalf("%d tickets labelled retro, want 4", len(byLabel.Items))
	}
	res := parse[store.ReminderResult](t, admin.must(http.StatusOK, "POST", "/api/v1/reminders/run", nil))
	if res.Reminders == 0 || res.Escalated == 0 {
		t.Fatalf("reminders = %+v: the overdue action was neither reminded nor escalated", res)
	}
	mentions := func(c *client, typ string) bool {
		ns, _, _ := c.notifications("")
		for _, n := range ns {
			if n.Type == typ && strings.Contains(string(n.Data), overdue.Key) {
				return true
			}
		}
		return false
	}
	if !mentions(contrib, "reminder") || !mentions(maint, "escalation") {
		t.Fatal("the overdue action's owner was not reminded, or its escalation did not reach the maintainer")
	}

	// Unlink: facilitator only; the ticket stays.
	contrib.must(http.StatusForbidden, "DELETE", retroPath(r.ID, "/actions/"+a.Key), nil)
	maint.must(http.StatusNotFound, "DELETE", retroPath(r.ID, "/actions/ACT-999"), nil)
	maint.must(http.StatusBadRequest, "DELETE", retroPath(r.ID, "/actions/OTHER-1"), nil)
	maint.must(http.StatusBadRequest, "DELETE", retroPath(r.ID, "/actions/"+overdue.Key+"x"), nil)
	// A retro with actions cannot be deleted; with none, it can.
	maint.must(http.StatusBadRequest, "DELETE", retroPath(r.ID, ""), nil)
	for _, it := range list.Items {
		maint.must(http.StatusOK, "DELETE", retroPath(r.ID, "/actions/"+it.Key), nil)
		if got := maint.ticket(it.Key); got.Key != it.Key {
			t.Fatalf("unlinking removed ticket %s", it.Key)
		}
	}
	if got := maint.actions(r.ID); len(got.Items) != 0 {
		t.Fatalf("%d actions after unlinking all", len(got.Items))
	}
	maint.must(http.StatusNoContent, "DELETE", retroPath(r.ID, ""), nil)
}

// The review at the start of a retro, the close that freezes the data, and what a closed retro refuses.
func TestRetroPreviousActionsAndClose(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("CLS")
	maint := e.login("maint@example.com", domain.RoleMember)
	contrib := e.login("contrib@example.com", domain.RoleMember)
	admin.setRole("CLS", maint.User.ID, domain.ProjectMaintainer)
	admin.setRole("CLS", contrib.User.ID, domain.ProjectContributor)
	sts := admin.statuses("CLS")

	// Sprint one: one committed ticket, finished.
	work := admin.createTicket("CLS", map[string]any{"title": "Build it", "points": 3})
	s1 := admin.newSprint("CLS", "Sprint one")
	admin.place(work.Key, map[string]any{"sprint_id": s1.ID})
	admin.startSprint(s1.ID, inDays(7))
	admin.moveTo(work.Key, "Done", sts)
	r1 := maint.newRetro(s1.ID)

	// A project with no earlier retro has nothing to review.
	none := parse[domain.PreviousActions](t, contrib.must(http.StatusOK, "GET", retroPath(r1.ID, "/previous-actions"), nil))
	if none.Retro != nil || len(none.Items) != 0 || len(none.Earlier) != 0 {
		t.Fatalf("first retro's previous actions = %+v", none)
	}
	contrib.must(http.StatusNotFound, "GET", retroPath(999999, "/previous-actions"), nil)

	// Close needs the reveal first, and a maintainer.
	maint.must(http.StatusBadRequest, "POST", retroPath(r1.ID, "/close"), nil)
	c1 := contrib.card(r1.ID, "keep", "Pairing")
	maint.must(http.StatusOK, "POST", retroPath(r1.ID, "/reveal"), nil)
	// Four actions: done on time, done late, open, overdue.
	doneOnTime := maint.addAction(r1.ID, map[string]any{"title": "On time", "assignee_id": contrib.User.ID, "due_date": inDays(3)}).Items[0]
	doneLate := maint.addAction(r1.ID, map[string]any{"title": "Late", "assignee_id": contrib.User.ID, "due_date": inDays(-2)}).Items[1]
	openOne := maint.addAction(r1.ID, map[string]any{"title": "Still open", "assignee_id": contrib.User.ID, "due_date": inDays(9), "card_id": c1}).Items[2]
	overdue := maint.addAction(r1.ID, map[string]any{"title": "Overdue", "assignee_id": maint.User.ID, "due_date": inDays(-4)}).Items[3]
	admin.moveTo(doneOnTime.Key, "Done", sts)
	admin.moveTo(doneLate.Key, "Done", sts)

	contrib.must(http.StatusForbidden, "POST", retroPath(r1.ID, "/close"), nil)
	closed := parse[domain.Retro](t, maint.must(http.StatusOK, "POST", retroPath(r1.ID, "/close"), nil))
	if closed.State != domain.RetroClosed || closed.ClosedAt == nil {
		t.Fatalf("closed retro = %+v", closed)
	}
	maint.must(http.StatusBadRequest, "POST", retroPath(r1.ID, "/close"), nil)

	// The data is frozen: deleting the sprint's ticket afterwards does not change what the team saw.
	before := maint.retroData(r1.ID)
	if !before.Frozen || len(before.Tickets) != 1 || before.Figures.Committed.Points != 3 {
		t.Fatalf("frozen data = frozen %v, %d tickets, committed %+v", before.Frozen, len(before.Tickets), before.Figures.Committed)
	}
	admin.must(http.StatusNoContent, "DELETE", "/api/v1/tickets/"+work.Key, nil)
	after := maint.retroData(r1.ID)
	var a, b []byte
	a, _ = json.Marshal(before)
	b, _ = json.Marshal(after)
	if string(a) != string(b) || len(after.Tickets) != 1 {
		t.Fatalf("frozen data changed after a ticket was deleted: %d tickets", len(after.Tickets))
	}

	// A closed retro is read-only; everything is still readable.
	maint.must(http.StatusBadRequest, "POST", retroPath(r1.ID, "/cards"), map[string]any{"column": "keep", "body": "late"})
	maint.must(http.StatusBadRequest, "PATCH", retroPath(r1.ID, fmt.Sprintf("/cards/%d", c1)), map[string]any{"body": "x"})
	contrib.must(http.StatusBadRequest, "PUT", retroPath(r1.ID, fmt.Sprintf("/votes/%d", c1)), map[string]any{"dots": 1})
	contrib.must(http.StatusBadRequest, "PUT", retroPath(r1.ID, "/pulse"), map[string]any{"score": 3})
	maint.must(http.StatusBadRequest, "PUT", retroPath(r1.ID, "/goal"), map[string]any{"result": "met"})
	maint.must(http.StatusBadRequest, "POST", retroPath(r1.ID, "/actions"), map[string]any{"title": "x", "assignee_id": maint.User.ID})
	maint.must(http.StatusBadRequest, "DELETE", retroPath(r1.ID, "/actions/"+overdue.Key), nil)
	maint.must(http.StatusBadRequest, "POST", retroPath(r1.ID, "/reveal"), nil)
	if got := contrib.board(r1.ID); got.State != domain.RetroClosed || len(got.Cards) != 1 {
		t.Fatalf("closed board = %+v", got)
	}
	// Action tickets carry on as ordinary tickets.
	contrib.must(http.StatusOK, "POST", "/api/v1/tickets/"+openOne.Key+"/transition", map[string]any{"status_id": sts["In Progress"]})

	// Sprint two's retro starts by reviewing sprint one's actions.
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"})
	s2 := admin.newSprint("CLS", "Sprint two")
	admin.startSprint(s2.ID, inDays(7))
	r2 := maint.newRetro(s2.ID)
	prev := parse[domain.PreviousActions](t, contrib.must(http.StatusOK, "GET", retroPath(r2.ID, "/previous-actions"), nil))
	if prev.Retro == nil || prev.Retro.ID != r1.ID || prev.Retro.Sprint != "Sprint one" || prev.Retro.State != domain.RetroClosed || len(prev.Items) != 4 {
		t.Fatalf("previous actions = %+v", prev)
	}
	want := map[string]string{doneOnTime.Key: domain.ActionDone, doneLate.Key: domain.ActionDoneLate, openOne.Key: domain.ActionOpen, overdue.Key: domain.ActionOverdue}
	for _, it := range prev.Items {
		if it.State != want[it.Key] {
			t.Errorf("%s (%s) is %s, want %s", it.Key, it.Title, it.State, want[it.Key])
		}
	}
	if len(prev.Earlier) != 0 {
		t.Fatalf("earlier open = %+v", prev.Earlier)
	}
	// Sprint three's retro reviews sprint two's (none) and carries in what is still unresolved from sprint one.
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s2.ID), map[string]any{"destination": "backlog"})
	s3 := admin.newSprint("CLS", "Sprint three")
	admin.startSprint(s3.ID, inDays(7))
	r3 := maint.newRetro(s3.ID)
	third := parse[domain.PreviousActions](t, contrib.must(http.StatusOK, "GET", retroPath(r3.ID, "/previous-actions"), nil))
	if third.Retro == nil || third.Retro.ID != r2.ID || len(third.Items) != 0 || len(third.Earlier) != 2 {
		t.Fatalf("third retro's review = %+v", third)
	}
	for _, it := range third.Earlier {
		if it.Key != openOne.Key && it.Key != overdue.Key {
			t.Errorf("%s is not still open from sprint one", it.Key)
		}
	}
}
