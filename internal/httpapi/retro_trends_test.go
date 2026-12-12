package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

func (c *client) trends(key string) domain.RetroTrends {
	c.t.Helper()
	return parse[domain.RetroTrends](c.t, c.must(http.StatusOK, "GET", "/api/v1/projects/"+key+"/retro-trends", nil))
}

// The trends read a project's retros together: whether the actions got done, how the pulse moved, and
// which topics came back; and they say nothing about who gave which score.
func TestRetroTrends(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("TRN")
	alice := e.login("alice@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	carol := e.login("carol@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	for _, c := range []*client{alice, bob, carol} {
		admin.setRole("TRN", c.User.ID, domain.ProjectContributor)
	}
	e.anon().must(http.StatusUnauthorized, "GET", "/api/v1/projects/TRN/retro-trends", nil)
	admin.must(http.StatusNotFound, "GET", "/api/v1/projects/NOPE/retro-trends", nil)

	// A project with no retros has empty lists, not nulls.
	if tr := viewer.trends("TRN"); tr.Retros == nil || tr.Themes == nil || len(tr.Retros) != 0 || tr.FollowThrough.Total != 0 {
		t.Fatalf("empty trends = %+v", tr)
	}

	// Retro one: a stop card, a pulse of 5, 4, 3, and two actions (one done, one past its due date).
	s1 := admin.newSprint("TRN", "Sprint one")
	admin.startSprint(s1.ID, inDays(7))
	r1 := admin.newRetro(s1.ID)
	old := alice.card(r1.ID, "stop", "Flaky tests")
	for c, score := range map[*client]int{alice: 5, bob: 4, carol: 3} {
		c.must(http.StatusOK, "PUT", retroPath(r1.ID, "/pulse"), map[string]any{"score": score})
	}
	admin.must(http.StatusOK, "POST", retroPath(r1.ID, "/reveal"), nil)
	sts := admin.statuses("TRN")
	good := admin.addAction(r1.ID, map[string]any{"title": "Fix the flake", "assignee_id": bob.User.ID, "due_date": inDays(10)})
	admin.addAction(r1.ID, map[string]any{"title": "Add retries", "assignee_id": bob.User.ID, "due_date": inDays(-3)})
	admin.moveTo(good.Items[0].Key, "Done", sts)
	admin.must(http.StatusOK, "POST", retroPath(r1.ID, "/close"), nil)

	// Retro two: the same theme again, and only two pulse answers.
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"})
	s2 := admin.newSprint("TRN", "Sprint two")
	admin.startSprint(s2.ID, inDays(7))
	r2 := admin.newRetro(s2.ID)
	again := bob.card(r2.ID, "stop", "Flaky tests are back")
	alice.must(http.StatusOK, "PUT", retroPath(r2.ID, "/pulse"), map[string]any{"score": 1})
	bob.must(http.StatusOK, "PUT", retroPath(r2.ID, "/pulse"), map[string]any{"score": 2})
	// While the retro is collecting its cards are secret, so nothing of it feeds the themes yet.
	admin.must(http.StatusOK, "POST", retroPath(r2.ID, "/reveal"), nil)
	bob.must(http.StatusOK, "PUT", retroPath(r2.ID, fmt.Sprintf("/cards/%d/repeat", again)), map[string]any{"repeat_of": old})

	for _, who := range []*client{viewer, alice, admin} { // anyone signed in reads it
		tr := who.trends("TRN")
		if len(tr.Retros) != 2 || tr.Retros[0].RetroID != r1.ID || tr.Retros[1].RetroID != r2.ID {
			t.Fatalf("retros (oldest first) = %+v", tr.Retros)
		}
		one, two := tr.Retros[0], tr.Retros[1]
		if one.Sprint != "Sprint one" || one.State != domain.RetroClosed || one.Actions.Total != 2 || one.Actions.Done != 1 || one.Actions.Overdue != 1 {
			t.Fatalf("retro one = %+v", one)
		}
		if one.Pulse == nil || *one.Pulse != 4 || one.PulseAnswers != 3 {
			t.Fatalf("retro one pulse = %v (%d answers), want 4 over 3", one.Pulse, one.PulseAnswers)
		}
		if two.Pulse != nil || two.PulseAnswers != 2 || two.Actions.Total != 0 || two.State != domain.RetroDiscussing {
			t.Fatalf("retro two = %+v: two answers must not show an average", two)
		}
		if tr.FollowThrough.Total != 2 || tr.FollowThrough.Done != 1 || tr.FollowThrough.Overdue != 1 {
			t.Fatalf("follow-through = %+v", tr.FollowThrough)
		}
		if len(tr.Themes) != 1 || tr.Themes[0].Retros != 2 || tr.Themes[0].Text != "Flaky tests are back" || tr.Themes[0].Column != "stop" ||
			strings.Join(tr.Themes[0].Sprints, ",") != "Sprint one,Sprint two" {
			t.Fatalf("themes = %+v", tr.Themes)
		}
	}

	// Nothing in the answer says who gave which score or who wrote a card.
	body := string(viewer.must(http.StatusOK, "GET", "/api/v1/projects/TRN/retro-trends", nil))
	for _, leak := range []string{"alice", "Alice", "bob", "carol", "score", "author"} {
		if strings.Contains(body, leak) {
			t.Fatalf("trends mention %q: %s", leak, body)
		}
	}
}
