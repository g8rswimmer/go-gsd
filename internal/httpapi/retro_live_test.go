package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

func retroViewers(b domain.RetroBoard) string {
	var ns []string
	for _, v := range b.Viewers {
		ns = append(ns, v.Name)
	}
	return strings.Join(ns, ",")
}

// TestRetroLiveStream checks that a retro's stream tells every watcher about a
// change and about people arriving and leaving, that it never carries a card
// (the board endpoint still hides it), and that it is separate from a grooming
// session that happens to have the same number.
func TestRetroLiveStream(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createScrumProject("RLV")
	ann := e.login("ann@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	admin.setRole("RLV", ann.User.ID, domain.ProjectContributor)
	admin.setRole("RLV", bob.User.ID, domain.ProjectContributor)
	sp := admin.newSprint("RLV", "S1")
	admin.startSprint(sp.ID, inDays(7))
	r := admin.newRetro(sp.ID)
	path := retroPath(r.ID, "/events")

	if resp, _ := e.anon().do("GET", path, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous stream = %d", resp.StatusCode)
	}
	admin.must(http.StatusNotFound, "GET", "/api/v1/retros/999999/events", nil)

	annStream := ann.openStream(path)
	if ct := annStream.resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("first event = %q", ev)
	}
	annStream.quiet(t)

	// Another retro's, or a grooming session's, changes are not this retro's.
	g := admin.newGrooming("RLV", "Same number maybe")
	admin.must(http.StatusOK, "PATCH", "/api/v1/grooming-sessions/"+fmt.Sprint(g.ID), map[string]any{"name": "Renamed"})
	annStream.quiet(t)

	// Someone arriving is a change, and shows as here now.
	bobStream := bob.openStream(path)
	if ev := bobStream.next(t); ev != "changed" {
		t.Fatalf("bob's first event = %q", ev)
	}
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann was not told bob joined: %q", ev)
	}
	if got := retroViewers(admin.board(r.ID)); got != "ann,bob" {
		t.Fatalf("viewers = %q", got)
	}

	// A card written by bob reaches ann's stream, but not ann's board.
	bob.card(r.ID, "keep", "bob's secret")
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann got %q after bob wrote", ev)
	}
	if b := ann.board(r.ID); len(b.Cards) != 0 || b.Counts["keep"] != 1 {
		t.Fatalf("ann sees bob's card through the refetch: %+v", b)
	}
	if ev := bobStream.next(t); ev != "changed" { // the writer is told too; the page refetches either way
		t.Fatalf("bob got %q after he wrote", ev)
	}

	// The reveal changes what ann may see, and she is told to look.
	admin.must(http.StatusOK, "POST", retroPath(r.ID, "/reveal"), nil)
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann got %q after the reveal", ev)
	}
	if b := ann.board(r.ID); len(b.Cards) != 1 || b.Cards[0].Body != "bob's secret" {
		t.Fatalf("ann after the reveal: %+v", b)
	}
	bobStream.next(t)

	// Leaving is announced and removes the viewer.
	bobStream.close()
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann was not told bob left: %q", ev)
	}
	if got := retroViewers(admin.board(r.ID)); got != "ann" {
		t.Fatalf("viewers after bob left = %q", got)
	}

	// Closing tells the viewers too.
	admin.must(http.StatusOK, "POST", retroPath(r.ID, "/close"), nil)
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann got %q after close", ev)
	}
}
