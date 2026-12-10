package httpapi

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

// maxStreamsPerUser caps how many live streams one person can hold open (a few
// tabs and devices), so a runaway client cannot exhaust the server's connections.
const maxStreamsPerUser = 10

// streamBatch is how long a stream waits after a change before telling its
// viewer, so a burst (everyone voting at once) goes out as one event instead of
// one per vote. Every event makes each viewer refetch the session, so without
// this a room of N people voting together costs N x N reads.
const streamBatch = 100 * time.Millisecond

// streamKeepalive is how often an idle stream sends a comment, so proxies and
// browsers do not drop it as dead.
const streamKeepalive = 15 * time.Second

// subscriber is one open live stream. ch holds at most one pending signal: a
// burst of changes coalesces into a single "refetch".
type subscriber struct {
	session int64
	user    domain.UserRef
	ch      chan struct{}
}

// groomingHub fans a session's changes out to the people watching it. It lives
// in this process, so it serves a single instance; running several would need a
// shared channel such as Postgres LISTEN/NOTIFY.
type groomingHub struct {
	mu      sync.Mutex
	subs    map[int64]map[*subscriber]struct{}
	perUser map[int64]int
}

func newGroomingHub() *groomingHub {
	return &groomingHub{subs: map[int64]map[*subscriber]struct{}{}, perUser: map[int64]int{}}
}

// join registers a stream for user on a session and tells the others someone
// arrived. It reports false when the person has too many streams open.
func (h *groomingHub) join(session int64, user domain.UserRef) (*subscriber, bool) {
	h.mu.Lock()
	if h.perUser[user.ID] >= maxStreamsPerUser {
		h.mu.Unlock()
		return nil, false
	}
	sub := &subscriber{session: session, user: user, ch: make(chan struct{}, 1)}
	if h.subs[session] == nil {
		h.subs[session] = map[*subscriber]struct{}{}
	}
	h.subs[session][sub] = struct{}{}
	h.perUser[user.ID]++
	for other := range h.subs[session] {
		if other != sub { // the newcomer is sent its own first event on connect
			other.signal()
		}
	}
	h.mu.Unlock()
	return sub, true
}

// leave removes a stream and tells the others someone left.
func (h *groomingHub) leave(sub *subscriber) {
	h.mu.Lock()
	delete(h.subs[sub.session], sub)
	if len(h.subs[sub.session]) == 0 {
		delete(h.subs, sub.session)
	}
	if h.perUser[sub.user.ID]--; h.perUser[sub.user.ID] <= 0 {
		delete(h.perUser, sub.user.ID)
	}
	h.mu.Unlock()
	h.publish(sub.session)
}

// publish signals every stream on the session to refetch it. It never blocks.
func (h *groomingHub) publish(session int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs[session] {
		sub.signal()
	}
}

func (s *subscriber) signal() {
	select {
	case s.ch <- struct{}{}:
	default: // a refetch is already pending
	}
}

// viewers lists the distinct people with a stream open on the session.
func (h *groomingHub) viewers(session int64) []domain.UserRef {
	h.mu.Lock()
	seen := map[int64]bool{}
	out := []domain.UserRef{}
	for sub := range h.subs[session] {
		if !seen[sub.user.ID] {
			seen[sub.user.ID] = true
			out = append(out, sub.user)
		}
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || (out[i].Name == out[j].Name && out[i].ID < out[j].ID)
	})
	return out
}

// groomingEvents is a Server-Sent Events stream for one session. It carries no
// data of its own, only "changed": the client then refetches the session, so
// what each person may see (their own card, nobody else's before the reveal) is
// decided in one place. A first "changed" is sent on connect so a reconnecting
// client resyncs.
func (s *Server) groomingEvents(w http.ResponseWriter, r *http.Request) {
	g, _, ok := s.loadGrooming(w, r)
	if !ok {
		return
	}
	u := userFrom(r.Context())
	sub, ok := s.hub.join(g.ID, domain.UserRef{ID: u.ID, Name: u.Name})
	if !ok {
		tooMany(w, time.Minute, "too many open live streams")
		return
	}
	defer s.hub.leave(sub)

	// A stream outlives the server's write timeout by design.
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		problem(w, http.StatusInternalServerError, "live updates are not available here")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // proxies must not hold the stream back
	w.WriteHeader(http.StatusOK)

	send := func(frame string) bool {
		if _, err := fmt.Fprint(w, frame); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 3000\nevent: changed\ndata: {}\n\n") {
		return
	}
	tick := time.NewTicker(streamKeepalive)
	defer tick.Stop()
	for {
		select {
		case <-sub.ch:
			select {
			case <-time.After(streamBatch):
			case <-r.Context().Done():
				return
			case <-s.StreamsDone:
				return
			}
			// Changes that arrived during the wait are covered by this event: the
			// viewer's refetch happens after it. A later change signals again.
			select {
			case <-sub.ch:
			default:
			}
			if !send("event: changed\ndata: {}\n\n") {
				return
			}
		case <-tick.C:
			if !send(": keepalive\n\n") {
				return
			}
		case <-r.Context().Done():
			return
		case <-s.StreamsDone:
			return
		}
	}
}
