package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

func retroPath(id int64, rest string) string { return fmt.Sprintf("/api/v1/retros/%d%s", id, rest) }

func (c *client) board(id int64) domain.RetroBoard {
	c.t.Helper()
	return parse[domain.RetroBoard](c.t, c.must(http.StatusOK, "GET", retroPath(id, "/board"), nil))
}

// card writes a card and returns its id.
func (c *client) card(id int64, column, body string) int64 {
	c.t.Helper()
	b := parse[domain.RetroBoard](c.t, c.must(http.StatusOK, "POST", retroPath(id, "/cards"), map[string]any{"column": column, "body": body}))
	for _, k := range b.Cards {
		if k.Body == body && k.Mine {
			return k.ID
		}
	}
	c.t.Fatalf("card %q not on the board", body)
	return 0
}

func findCard(t *testing.T, b domain.RetroBoard, id int64) domain.RetroCard {
	t.Helper()
	for _, c := range b.Cards {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("card %d is not on the board", id)
	return domain.RetroCard{}
}

// TestRetroCardsAreHiddenUntilReveal checks, for every role, that nobody sees
// another person's card or its author before the facilitator reveals, and that
// no individual pulse score is ever returned.
func TestRetroCardsAreHiddenUntilReveal(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("RCD")
	maint := e.login("maint@example.com", domain.RoleMember)
	padmin := e.login("padmin@example.com", domain.RoleMember)
	alice := e.login("alice@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	carol := e.login("carol@example.com", domain.RoleMember)
	viewer := e.login("viewer@example.com", domain.RoleMember)
	admin.setRole("RCD", maint.User.ID, domain.ProjectMaintainer)
	admin.setRole("RCD", padmin.User.ID, domain.ProjectAdmin)
	for _, c := range []*client{alice, bob, carol} {
		admin.setRole("RCD", c.User.ID, domain.ProjectContributor)
	}
	sp := admin.newSprint("RCD", "S1")
	admin.startSprint(sp.ID, inDays(7))
	r := maint.newRetro(sp.ID)

	// A viewer cannot write; cards must have text and a real column.
	viewer.must(http.StatusForbidden, "POST", retroPath(r.ID, "/cards"), map[string]any{"column": "keep", "body": "x"})
	alice.must(http.StatusBadRequest, "POST", retroPath(r.ID, "/cards"), map[string]any{"column": "keep", "body": "  "})
	alice.must(http.StatusBadRequest, "POST", retroPath(r.ID, "/cards"), map[string]any{"column": "mad", "body": "x"})
	alice.must(http.StatusBadRequest, "POST", retroPath(r.ID, "/cards"), map[string]any{"column": "keep", "body": strings.Repeat("x", 501)})

	secret1, secret2, secret3 := "Pairing sessions helped", "Too many status meetings", "Try mobbing on bugs"
	a1 := alice.card(r.ID, "keep", secret1)
	b1 := bob.card(r.ID, "stop", secret2)
	bob.card(r.ID, "start", secret3)

	// Before the reveal each person sees only their own cards; everyone sees the counts.
	for name, c := range map[string]*client{"maint": maint, "padmin": padmin, "admin": admin, "viewer": viewer, "carol": carol} {
		raw := string(c.must(http.StatusOK, "GET", retroPath(r.ID, "/board"), nil))
		b := parse[domain.RetroBoard](t, []byte(raw))
		if len(b.Cards) != 0 || b.Counts["keep"] != 1 || b.Counts["stop"] != 1 || b.Counts["start"] != 1 {
			t.Fatalf("%s sees cards=%d counts=%v before the reveal", name, len(b.Cards), b.Counts)
		}
		for _, s := range []string{secret1, secret2, secret3, "alice", "bob"} {
			if strings.Contains(strings.ToLower(raw), strings.ToLower(s)) {
				t.Fatalf("%s's board leaks %q before the reveal: %s", name, s, raw)
			}
		}
	}
	ab, bb := alice.board(r.ID), bob.board(r.ID)
	if len(ab.Cards) != 1 || ab.Cards[0].Body != secret1 || !ab.Cards[0].Mine || ab.Cards[0].Author == nil {
		t.Fatalf("alice's board = %+v", ab.Cards)
	}
	if len(bb.Cards) != 2 {
		t.Fatalf("bob's board has %d cards, want his 2", len(bb.Cards))
	}

	// Another person's card is not found, whether to change, delete, mark, or vote on it.
	alice.must(http.StatusNotFound, "PATCH", retroPath(r.ID, fmt.Sprintf("/cards/%d", b1)), map[string]any{"body": "mine now"})
	alice.must(http.StatusNotFound, "DELETE", retroPath(r.ID, fmt.Sprintf("/cards/%d", b1)), nil)
	maint.must(http.StatusNotFound, "DELETE", retroPath(r.ID, fmt.Sprintf("/cards/%d", b1)), nil)
	alice.must(http.StatusNotFound, "PUT", retroPath(r.ID, fmt.Sprintf("/cards/%d/repeat", b1)), map[string]any{"repeat_of": nil})
	// Voting and grouping wait for the reveal.
	alice.must(http.StatusBadRequest, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", a1)), map[string]any{"dots": 1})
	maint.must(http.StatusBadRequest, "POST", retroPath(r.ID, fmt.Sprintf("/cards/%d/merge", a1)), map[string]any{"into": b1})

	// Your own card can be edited and deleted while collecting.
	alice.must(http.StatusOK, "PATCH", retroPath(r.ID, fmt.Sprintf("/cards/%d", a1)), map[string]any{"body": secret1 + "!"})
	if got := alice.board(r.ID).Cards[0].Body; got != secret1+"!" {
		t.Fatalf("edited card = %q", got)
	}
	tmp := alice.card(r.ID, "stop", "Oops")
	alice.must(http.StatusOK, "DELETE", retroPath(r.ID, fmt.Sprintf("/cards/%d", tmp)), nil)
	if maint.board(r.ID).Counts["stop"] != 1 {
		t.Fatalf("a deleted card still counts")
	}

	// The pulse: no average below three answers, never anyone's score but your own.
	viewer.must(http.StatusForbidden, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": 3})
	alice.must(http.StatusBadRequest, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": 6})
	alice.must(http.StatusBadRequest, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": 0})
	alice.must(http.StatusOK, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": 4})
	bob.must(http.StatusOK, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": 2})
	for name, c := range map[string]*client{"alice": alice, "bob": bob, "viewer": viewer, "maint": maint} {
		p := c.board(r.ID).Pulse
		if !p.Enabled || p.Answers != 2 || p.Average != nil {
			t.Fatalf("%s sees pulse %+v with two answers", name, p)
		}
	}
	if p := alice.board(r.ID).Pulse; p.Mine == nil || *p.Mine != 4 {
		t.Fatalf("alice's own score = %v", p.Mine)
	}
	if p := viewer.board(r.ID).Pulse; p.Mine != nil {
		t.Fatalf("a viewer who did not answer has a score: %v", *p.Mine)
	}
	carol.must(http.StatusOK, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": 3})
	p := viewer.board(r.ID).Pulse
	if p.Answers != 3 || p.Average == nil || *p.Average != 3 {
		t.Fatalf("pulse with three answers = %+v", p)
	}
	raw := string(viewer.must(http.StatusOK, "GET", retroPath(r.ID, "/board"), nil))
	if strings.Contains(raw, `"score"`) || strings.Contains(raw, "user") {
		t.Fatalf("the board carries individual pulse data: %s", raw)
	}
	carol.must(http.StatusOK, "PUT", retroPath(r.ID, "/pulse"), map[string]any{"score": nil})
	if p := viewer.board(r.ID).Pulse; p.Answers != 2 || p.Average != nil {
		t.Fatalf("withdrawn score still counts: %+v", p)
	}

	// Reveal: maintainers only, once.
	alice.must(http.StatusForbidden, "POST", retroPath(r.ID, "/reveal"), nil)
	revealed := parse[domain.RetroBoard](t, maint.must(http.StatusOK, "POST", retroPath(r.ID, "/reveal"), nil))
	if revealed.State != domain.RetroDiscussing || len(revealed.Cards) != 3 {
		t.Fatalf("after the reveal: state %s, %d cards", revealed.State, len(revealed.Cards))
	}
	maint.must(http.StatusBadRequest, "POST", retroPath(r.ID, "/reveal"), nil)
	for name, c := range map[string]*client{"viewer": viewer, "carol": carol, "alice": alice} {
		b := c.board(r.ID)
		if len(b.Cards) != 3 {
			t.Fatalf("%s sees %d cards after the reveal", name, len(b.Cards))
		}
		for _, k := range b.Cards {
			if k.Author == nil {
				t.Fatalf("%s: card %q has no author after the reveal", name, k.Body)
			}
		}
	}
	if !retroMine(alice.board(r.ID), a1) || retroMine(carol.board(r.ID), a1) {
		t.Fatal("mine is wrong on a revealed board")
	}

	// Late cards still go in, but cannot be edited or deleted by their author afterwards.
	late := bob.card(r.ID, "keep", "Pairing is great")
	bob.must(http.StatusBadRequest, "PATCH", retroPath(r.ID, fmt.Sprintf("/cards/%d", late)), map[string]any{"body": "edited"})
	bob.must(http.StatusBadRequest, "DELETE", retroPath(r.ID, fmt.Sprintf("/cards/%d", late)), nil)
	alice.must(http.StatusForbidden, "PATCH", retroPath(r.ID, fmt.Sprintf("/cards/%d", late)), map[string]any{"body": "x"})

	// Dots: three each, in any split, on group heads only.
	merge := retroPath(r.ID, fmt.Sprintf("/cards/%d/merge", late))
	alice.must(http.StatusForbidden, "POST", merge, map[string]any{"into": a1})
	maint.must(http.StatusBadRequest, "POST", merge, map[string]any{"into": b1})     // another column
	maint.must(http.StatusBadRequest, "POST", merge, map[string]any{"into": late})   // itself
	maint.must(http.StatusBadRequest, "POST", merge, map[string]any{"into": 999999}) // not in this retro
	bob.must(http.StatusOK, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", late)), map[string]any{"dots": 1})
	alice.must(http.StatusOK, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", a1)), map[string]any{"dots": 2})
	// Merging moves the dots on the merged card to the group head.
	grouped := parse[domain.RetroBoard](t, maint.must(http.StatusOK, "POST", merge, map[string]any{"into": a1}))
	head, member := findCard(t, grouped, a1), findCard(t, grouped, late)
	if head.Votes != 3 || member.MergedInto == nil || *member.MergedInto != a1 || member.Votes != 0 {
		t.Fatalf("after merging: head votes %d, member %+v", head.Votes, member)
	}
	if bb := bob.board(r.ID); findCard(t, bb, a1).MyDots != 1 || bb.DotsLeft != 2 {
		t.Fatalf("bob after the merge: dots on head %d, left %d", findCard(t, bb, a1).MyDots, bb.DotsLeft)
	}
	bob.must(http.StatusBadRequest, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", late)), map[string]any{"dots": 1}) // not a head
	// The budget: alice has 2 on the head, so 1 more is the most she has left.
	alice.must(http.StatusBadRequest, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", b1)), map[string]any{"dots": 2})
	alice.must(http.StatusOK, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", b1)), map[string]any{"dots": 1})
	alice.must(http.StatusBadRequest, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", a1)), map[string]any{"dots": 3})
	if ab := alice.board(r.ID); ab.DotsLeft != 0 || findCard(t, ab, b1).Votes != 1 || findCard(t, ab, b1).MyDots != 1 {
		t.Fatalf("alice's dots left %d", ab.DotsLeft)
	}
	// Taking dots off gives them back.
	alice.must(http.StatusOK, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", b1)), map[string]any{"dots": 0})
	if ab := alice.board(r.ID); ab.DotsLeft != 1 {
		t.Fatalf("alice's dots left after taking some off: %d", ab.DotsLeft)
	}
	viewer.must(http.StatusForbidden, "PUT", retroPath(r.ID, fmt.Sprintf("/votes/%d", a1)), map[string]any{"dots": 1})
	// The votes of others show only as totals.
	if raw := string(viewer.must(http.StatusOK, "GET", retroPath(r.ID, "/board"), nil)); strings.Contains(raw, `"user_id"`) {
		t.Fatalf("the board names who voted: %s", raw)
	}

	// Split a card off again; delete a head and the cards under it stand alone.
	split := parse[domain.RetroBoard](t, maint.must(http.StatusOK, "POST", merge, map[string]any{"into": nil}))
	if findCard(t, split, late).MergedInto != nil {
		t.Fatal("split card is still merged")
	}
	maint.must(http.StatusBadRequest, "POST", merge, map[string]any{"into": nil}) // not in a group
	maint.must(http.StatusOK, "POST", merge, map[string]any{"into": a1})
	after := parse[domain.RetroBoard](t, maint.must(http.StatusOK, "DELETE", retroPath(r.ID, fmt.Sprintf("/cards/%d", a1)), nil))
	if findCard(t, after, late).MergedInto != nil || len(after.Cards) != 3 {
		t.Fatalf("after deleting the head: %+v", after.Cards)
	}
	// Reading keeps working for everyone, and the votes went with the deleted card.
	if v := alice.board(r.ID); v.DotsLeft != 3 {
		t.Fatalf("alice's dots after the head was deleted = %d", v.DotsLeft)
	}
}

func retroMine(b domain.RetroBoard, id int64) bool {
	for _, c := range b.Cards {
		if c.ID == id {
			return c.Mine
		}
	}
	return false
}

// TestRetroRepeatedThemes marks a card as one that came up in an earlier retro.
func TestRetroRepeatedThemes(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("RPT")
	alice := e.login("alice@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	admin.setRole("RPT", alice.User.ID, domain.ProjectContributor)
	admin.setRole("RPT", bob.User.ID, domain.ProjectContributor)

	s1 := admin.newSprint("RPT", "Sprint one")
	admin.startSprint(s1.ID, inDays(7))
	r1 := admin.newRetro(s1.ID)
	old := alice.card(r1.ID, "stop", "Flaky tests")

	s2 := admin.newSprint("RPT", "Sprint two")
	admin.must(http.StatusOK, "POST", fmt.Sprintf("/api/v1/sprints/%d/complete", s1.ID), map[string]any{"destination": "backlog"})
	admin.startSprint(s2.ID, inDays(7))
	r2 := admin.newRetro(s2.ID)
	again := bob.card(r2.ID, "stop", "Flaky tests again")
	earlier := func(c *client, column string) []domain.RepeatRef {
		return parse[items[domain.RepeatRef]](t, c.must(http.StatusOK, "GET", retroPath(r2.ID, "/earlier-cards?column="+column), nil)).Items
	}
	repeat := retroPath(r2.ID, fmt.Sprintf("/cards/%d/repeat", again))

	// An earlier retro still collecting has secrets, so nothing of it is offered or accepted.
	if got := earlier(bob, "stop"); len(got) != 0 {
		t.Fatalf("offered cards of a retro still collecting: %+v", got)
	}
	bob.must(http.StatusBadRequest, "PUT", repeat, map[string]any{"repeat_of": old})
	admin.must(http.StatusOK, "POST", retroPath(r1.ID, "/reveal"), nil)

	got := earlier(bob, "stop")
	if len(got) != 1 || got[0].CardID != old || got[0].Body != "Flaky tests" || got[0].Sprint != "Sprint one" {
		t.Fatalf("earlier cards = %+v", got)
	}
	if got := earlier(bob, "start"); len(got) != 0 {
		t.Fatalf("earlier start cards = %+v", got)
	}
	bob.must(http.StatusBadRequest, "GET", retroPath(r2.ID, "/earlier-cards?column=mad"), nil)

	// Only a real card of an earlier retro can be repeated, not one of this retro.
	bob.must(http.StatusBadRequest, "PUT", repeat, map[string]any{"repeat_of": again})
	bob.must(http.StatusBadRequest, "PUT", repeat, map[string]any{"repeat_of": 999999})
	// Before the reveal a card is its author's alone, so the facilitator cannot reach it either.
	alice.must(http.StatusNotFound, "PUT", repeat, map[string]any{"repeat_of": old})
	admin.must(http.StatusNotFound, "PUT", repeat, map[string]any{"repeat_of": old})

	b := parse[domain.RetroBoard](t, bob.must(http.StatusOK, "PUT", repeat, map[string]any{"repeat_of": old}))
	if r := findCard(t, b, again).Repeat; r == nil || r.CardID != old || r.Body != "Flaky tests" || r.Sprint != "Sprint one" {
		t.Fatalf("repeat = %+v", r)
	}
	// Once revealed, the facilitator can clear it, and a contributor who is not the author cannot.
	admin.must(http.StatusOK, "POST", retroPath(r2.ID, "/reveal"), nil)
	alice.must(http.StatusForbidden, "PUT", repeat, map[string]any{"repeat_of": nil})
	cleared := parse[domain.RetroBoard](t, admin.must(http.StatusOK, "PUT", repeat, map[string]any{"repeat_of": nil}))
	if findCard(t, cleared, again).Repeat != nil {
		t.Fatal("repeat mark was not cleared")
	}
}
