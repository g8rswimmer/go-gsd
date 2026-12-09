package httpapi

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestGroomingVotingPrivacyAndStats(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("VOT")
	a := admin.createTicket("VOT", map[string]any{"type": "story", "title": "A"}).Key
	b := admin.createTicket("VOT", map[string]any{"type": "story", "title": "B"}).Key
	ann := e.login("ann@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	cy := e.login("cy@example.com", domain.RoleMember)
	watcher := e.login("watcher@example.com", domain.RoleMember)
	admin.setRole("VOT", ann.User.ID, domain.ProjectContributor)
	admin.setRole("VOT", bob.User.ID, domain.ProjectContributor)
	admin.setRole("VOT", cy.User.ID, domain.ProjectContributor)

	g := admin.newGrooming("VOT", "Vote")
	base := fmt.Sprintf("/api/v1/grooming-sessions/%d", g.ID)
	admin.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{a, b}})

	// Nothing opens until the session starts.
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a+"/open", nil)
	admin.must(http.StatusOK, "POST", base+"/start", nil)
	vote := func(c *client, want int, body map[string]any) {
		c.must(want, "PUT", base+"/tickets/"+a+"/vote", body)
	}
	vote(ann, http.StatusBadRequest, map[string]any{"points": 5}) // not open yet
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a+"/open", nil)
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a+"/reveal", nil) // nobody voted

	vote(ann, http.StatusOK, map[string]any{"points": 3})
	vote(bob, http.StatusOK, map[string]any{"points": 8})
	vote(cy, http.StatusOK, map[string]any{"unsure": true})
	vote(ann, http.StatusOK, map[string]any{"points": 5}) // changed her mind
	vote(ann, http.StatusBadRequest, map[string]any{"points": 4})
	vote(ann, http.StatusBadRequest, map[string]any{})
	vote(ann, http.StatusBadRequest, map[string]any{"points": 5, "unsure": true})
	vote(watcher, http.StatusForbidden, map[string]any{"points": 5})

	// Before the reveal nobody sees anyone else's card, in any response or role.
	for name, c := range map[string]*client{"ann": ann, "bob": bob, "admin": admin, "watcher": watcher} {
		raw := c.must(http.StatusOK, "GET", base, nil)
		d := parse[domain.GroomingDetail](t, raw)
		if d.Current == nil || d.Current.State != domain.QueueVoting || len(d.Current.Votes) != 3 || d.Current.Stats != nil {
			t.Fatalf("%s sees %+v", name, d.Current)
		}
		for _, v := range d.Current.Votes {
			if (name == "ann" && v.User.ID == ann.User.ID) || (name == "bob" && v.User.ID == bob.User.ID) {
				if v.Value == nil {
					t.Fatalf("%s cannot see own card", name)
				}
			} else if v.Value != nil || v.Unsure {
				t.Fatalf("%s sees %s's card before the reveal: %+v", name, v.User.Name, v)
			}
		}
		if (name == "ann" || name == "bob") != (d.Current.MyVote != nil) {
			t.Fatalf("%s my_vote = %+v", name, d.Current.MyVote)
		}
	}
	if d := parse[domain.GroomingDetail](t, ann.must(http.StatusOK, "GET", base, nil)); *d.Current.MyVote.Value != 5 {
		t.Fatalf("ann's changed card = %+v", d.Current.MyVote)
	}

	// Only maintainers reveal.
	ann.must(http.StatusForbidden, "POST", base+"/tickets/"+a+"/reveal", nil)
	d := parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+a+"/reveal", nil))
	st := d.Current.Stats
	if d.Current.State != domain.QueueRevealed || st == nil || st.Count != 2 || st.Unsure != 1 || *st.Low != 5 || *st.High != 8 ||
		*st.Average != 6.5 || *st.Suggested != 8 || st.Consensus {
		t.Fatalf("revealed = %+v stats %+v", d.Current, st)
	}
	for _, v := range d.Current.Votes {
		if v.Value == nil && !v.Unsure {
			t.Fatalf("revealed vote hides its card: %+v", v)
		}
	}
	vote(ann, http.StatusBadRequest, map[string]any{"points": 3}) // revealed rounds are closed to votes

	// Re-vote begins round 2 with a clean slate; round 1's votes stay in the database.
	d = parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+a+"/revote", nil))
	if d.Current.Round != 2 || d.Current.State != domain.QueueVoting || len(d.Current.Votes) != 0 || d.Current.Stats != nil {
		t.Fatalf("round 2 = %+v", d.Current)
	}
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a+"/revote", nil)
	vote(ann, http.StatusOK, map[string]any{"points": 5})
	vote(bob, http.StatusOK, map[string]any{"points": 5})
	d = parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+a+"/reveal", nil))
	if st := d.Current.Stats; !st.Consensus || *st.Suggested != 5 {
		t.Fatalf("round 2 stats = %+v", st)
	}

	// Opening another ticket puts this one back in the queue.
	d = parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+b+"/open", nil))
	if d.Current.TicketKey != b || d.Tickets[0].State != domain.QueuePending || d.Tickets[1].State != domain.QueueVoting {
		t.Fatalf("after switching = %+v", d)
	}
	admin.must(http.StatusNotFound, "POST", base+"/tickets/VOT-99/open", nil)
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/OTH-1/open", nil)

	// Closed sessions take no more votes.
	admin.must(http.StatusOK, "POST", base+"/close", nil)
	bob.must(http.StatusBadRequest, "PUT", base+"/tickets/"+b+"/vote", map[string]any{"points": 2})
}

func TestGroomingAcceptWritesPointsToTheTicket(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("ACC")
	a := admin.createTicket("ACC", map[string]any{"type": "story", "title": "A", "points": 2})
	b := admin.createTicket("ACC", map[string]any{"type": "story", "title": "B"})
	ann := e.login("ann@example.com", domain.RoleMember)
	admin.setRole("ACC", ann.User.ID, domain.ProjectContributor)

	g := admin.newGrooming("ACC", "Accept")
	base := fmt.Sprintf("/api/v1/grooming-sessions/%d", g.ID)
	admin.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{a.Key, b.Key}})
	admin.must(http.StatusOK, "POST", base+"/start", nil)

	pts := func(key string) *int {
		return parse[domain.Ticket](t, admin.must(http.StatusOK, "GET", "/api/v1/tickets/"+key, nil)).Points
	}
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a.Key+"/open", nil)
	ann.must(http.StatusOK, "PUT", base+"/tickets/"+a.Key+"/vote", map[string]any{"points": 5})
	admin.must(http.StatusOK, "PUT", base+"/tickets/"+a.Key+"/vote", map[string]any{"points": 5})

	// Accepting needs the reveal first, and a card from the deck, from a maintainer.
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{"points": 5})
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a.Key+"/reveal", nil)
	ann.must(http.StatusForbidden, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{"points": 5})
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{"points": 4})
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{})
	if p := pts(a.Key); p == nil || *p != 2 {
		t.Fatalf("points changed before accepting: %v", p)
	}

	d := parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{"points": 5}))
	if p := pts(a.Key); p == nil || *p != 5 {
		t.Fatalf("ticket points = %v, want 5", p)
	}
	if d.Tickets[0].State != domain.QueueAccepted || *d.Tickets[0].FinalPoints != 5 || *d.Tickets[0].Points != 5 ||
		d.AcceptedCount != 1 || d.AcceptedPoints != 5 || d.Current != nil {
		t.Fatalf("after accept = %+v", d)
	}
	// It is an ordinary points edit in the ticket's history.
	hist := string(admin.must(http.StatusOK, "GET", "/api/v1/tickets/"+a.Key+"/history", nil))
	if !strings.Contains(hist, `"points"`) || !strings.Contains(hist, "field_changed") {
		t.Fatalf("history lacks the points change: %s", hist)
	}
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{"points": 8})
	admin.must(http.StatusBadRequest, "POST", base+"/tickets/"+a.Key+"/skip", nil)

	// Skipping leaves the ticket alone; it can be opened again for a fresh round.
	admin.must(http.StatusOK, "POST", base+"/tickets/"+b.Key+"/open", nil)
	d = parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+b.Key+"/skip", nil))
	if d.Tickets[1].State != domain.QueueSkipped || d.SkippedCount != 1 || d.Current != nil || pts(b.Key) != nil {
		t.Fatalf("after skip = %+v", d)
	}
	d = parse[domain.GroomingDetail](t, admin.must(http.StatusOK, "POST", base+"/tickets/"+b.Key+"/open", nil))
	if d.Current == nil || d.Current.Round != 2 || d.SkippedCount != 0 {
		t.Fatalf("reopened = %+v", d.Current)
	}

	// Re-estimating an accepted ticket starts a new round and replaces the points.
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a.Key+"/open", nil)
	admin.must(http.StatusOK, "PUT", base+"/tickets/"+a.Key+"/vote", map[string]any{"points": 13})
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a.Key+"/reveal", nil)
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a.Key+"/accept", map[string]any{"points": 13})
	if p := pts(a.Key); *p != 13 {
		t.Fatalf("re-estimated points = %d", *p)
	}
}

// stream is an open live stream: events delivers each "event:" name as it arrives.
type stream struct {
	resp   *http.Response
	events chan string
	cancel context.CancelFunc
}

func (c *client) openStream(path string) *stream {
	c.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", c.base+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		cancel()
		c.t.Fatal(err)
	}
	st := &stream{resp: resp, events: make(chan string, 32), cancel: cancel}
	c.t.Cleanup(st.close)
	go func() {
		defer close(st.events)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if name, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				st.events <- name
			}
		}
	}()
	return st
}

func (s *stream) close() { s.cancel(); s.resp.Body.Close() }

// next waits for the next event, failing if none arrives in time.
func (s *stream) next(t *testing.T) string {
	t.Helper()
	select {
	case ev, ok := <-s.events:
		if !ok {
			t.Fatal("stream ended")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("no event within 5s")
	}
	return ""
}

// quiet fails if an event arrives within a short while.
func (s *stream) quiet(t *testing.T) {
	t.Helper()
	select {
	case ev := <-s.events:
		t.Fatalf("unexpected event %q", ev)
	case <-time.After(300 * time.Millisecond):
	}
}

func viewerNames(d domain.GroomingDetail) string {
	var ns []string
	for _, v := range d.Viewers {
		ns = append(ns, v.Name)
	}
	return strings.Join(ns, ",")
}

func TestGroomingLiveStream(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("LIV")
	a := admin.createTicket("LIV", map[string]any{"type": "story", "title": "A"}).Key
	ann := e.login("ann@example.com", domain.RoleMember)
	bob := e.login("bob@example.com", domain.RoleMember)
	admin.setRole("LIV", ann.User.ID, domain.ProjectContributor)
	admin.setRole("LIV", bob.User.ID, domain.ProjectContributor)

	g := admin.newGrooming("LIV", "Live")
	base := fmt.Sprintf("/api/v1/grooming-sessions/%d", g.ID)
	admin.must(http.StatusOK, "POST", base+"/tickets", map[string]any{"keys": []string{a}})
	admin.must(http.StatusOK, "POST", base+"/start", nil)

	// Signed-in people only, and only for sessions that exist.
	if resp, _ := e.anon().do("GET", base+"/events", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous stream = %d", resp.StatusCode)
	}
	admin.must(http.StatusNotFound, "GET", "/api/v1/grooming-sessions/999999/events", nil)

	// Connecting delivers an immediate "changed" so a reconnecting client resyncs.
	annStream := ann.openStream(base + "/events")
	if ct := annStream.resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("first event = %q", ev)
	}
	annStream.quiet(t)

	// Someone else joining is a change too, and shows in the viewers.
	bobStream := bob.openStream(base + "/events")
	if ev := bobStream.next(t); ev != "changed" {
		t.Fatalf("bob's first event = %q", ev)
	}
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann was not told bob joined: %q", ev)
	}
	if got := viewerNames(admin.grooming(g.ID)); got != "ann,bob" {
		t.Fatalf("viewers = %q", got)
	}

	// A change by anyone reaches every viewer; a burst coalesces.
	admin.must(http.StatusOK, "POST", base+"/tickets/"+a+"/open", nil)
	for name, s := range map[string]*stream{"ann": annStream, "bob": bobStream} {
		if ev := s.next(t); ev != "changed" {
			t.Fatalf("%s got %q after open", name, ev)
		}
	}
	bob.must(http.StatusOK, "PUT", base+"/tickets/"+a+"/vote", map[string]any{"points": 5})
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann got %q after bob voted", ev)
	}

	// The stream carries no votes; what ann may see still comes from the session endpoint.
	d := ann.grooming(g.ID)
	if d.Current == nil || len(d.Current.Votes) != 1 || d.Current.Votes[0].Value != nil {
		t.Fatalf("ann sees bob's card through the refetch: %+v", d.Current)
	}

	// Leaving is announced and removes the viewer.
	bobStream.close()
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann was not told bob left: %q", ev)
	}
	if got := viewerNames(admin.grooming(g.ID)); got != "ann" {
		t.Fatalf("viewers after bob left = %q", got)
	}

	// Closing and deleting the session tell the viewers, who then see it gone.
	admin.must(http.StatusOK, "POST", base+"/close", nil)
	if ev := annStream.next(t); ev != "changed" {
		t.Fatalf("ann got %q after close", ev)
	}
}

func TestGroomingStreamsPerPersonAreCapped(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	admin.createProject("CAP")
	g := admin.newGrooming("CAP", "Cap")
	base := fmt.Sprintf("/api/v1/grooming-sessions/%d/events", g.ID)
	for i := 0; i < maxStreamsPerUser; i++ {
		s := admin.openStream(base)
		if ev := s.next(t); ev != "changed" {
			t.Fatalf("stream %d first event = %q", i, ev)
		}
	}
	admin.must(http.StatusTooManyRequests, "GET", base, nil)
	// Another person is unaffected.
	other := e.login("other@example.com", domain.RoleMember)
	other.openStream(base).next(t)
}
