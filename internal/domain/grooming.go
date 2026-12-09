package domain

import (
	"fmt"
	"sort"
	"time"
)

// Grooming session states.
const (
	GroomingPlanned = "planned"
	GroomingActive  = "active"
	GroomingClosed  = "closed"
)

// Grooming queue states for a ticket in a session.
const (
	QueuePending  = "pending"
	QueueVoting   = "voting"
	QueueRevealed = "revealed"
	QueueAccepted = "accepted"
	QueueSkipped  = "skipped"
)

// Deck is the planning poker deck. A vote of "?" means "cannot estimate" and is
// stored as no value; it never counts toward the statistics.
var Deck = []int{1, 2, 3, 5, 8, 13}

// ValidateDeckValue checks that p is a card in the deck.
func ValidateDeckValue(p int) error {
	for _, v := range Deck {
		if v == p {
			return nil
		}
	}
	return fmt.Errorf("points must be one of %v", Deck)
}

// GroomingSession is a planning poker session.
type GroomingSession struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	State          string     `json:"state"`
	Facilitator    UserRef    `json:"facilitator"`
	Version        int64      `json:"version"`
	TicketCount    int        `json:"ticket_count"`
	AcceptedCount  int        `json:"accepted_count"`
	SkippedCount   int        `json:"skipped_count"`
	AcceptedPoints int        `json:"accepted_points"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at"`
	ClosedAt       *time.Time `json:"closed_at"`
}

// GroomingTicket is a queued ticket with enough detail to preview it.
type GroomingTicket struct {
	Key         string     `json:"key"`
	Title       string     `json:"title"`
	Type        TicketType `json:"type"`
	Description string     `json:"description"`
	Points      *int       `json:"points"` // the ticket's current estimate
	State       string     `json:"state"`
	Position    int        `json:"position"`
	Round       int        `json:"round"`
	FinalPoints *int       `json:"final_points"`
}

// GroomingVote is one participant's vote in the current round. Until the round
// is revealed, only the viewer's own vote carries its card; everyone else's is
// just "has voted". Unsure is a "?" card.
type GroomingVote struct {
	User   UserRef `json:"user"`
	Value  *int    `json:"value,omitempty"`
	Unsure bool    `json:"unsure,omitempty"`
}

// GroomingRound is the ticket being estimated and where its voting stands.
type GroomingRound struct {
	TicketKey string         `json:"ticket_key"`
	Round     int            `json:"round"`
	State     string         `json:"state"` // voting or revealed
	Votes     []GroomingVote `json:"votes"`
	MyVote    *GroomingVote  `json:"my_vote"`
	Stats     *VoteStats     `json:"stats"` // only once revealed
}

// GroomingDetail is a session together with its ordered queue and, while a
// ticket is open, the state of its voting as seen by the requesting viewer.
type GroomingDetail struct {
	GroomingSession
	Tickets []GroomingTicket `json:"tickets"`
	Current *GroomingRound   `json:"current"`
	Viewers []UserRef        `json:"viewers"` // people connected to the live stream right now
}

// VoteStats summarizes a revealed round. Votes of "?" are counted but excluded
// from every other figure; with no numeric votes the figures are nil.
type VoteStats struct {
	Count        int         `json:"count"`  // numeric votes
	Unsure       int         `json:"unsure"` // "?" votes
	Average      *float64    `json:"average"`
	Median       *float64    `json:"median"`
	Low          *int        `json:"low"`
	High         *int        `json:"high"`
	Spread       *int        `json:"spread"` // high - low
	Consensus    bool        `json:"consensus"`
	Suggested    *int        `json:"suggested"` // consensus value, else average rounded to the nearest card
	Distribution map[int]int `json:"distribution"`
}

// Stats computes the statistics for votes; a nil entry is a "?".
func Stats(votes []*int) VoteStats {
	st := VoteStats{Distribution: map[int]int{}}
	var nums []int
	for _, v := range votes {
		if v == nil {
			st.Unsure++
			continue
		}
		nums = append(nums, *v)
		st.Distribution[*v]++
	}
	st.Count = len(nums)
	if st.Count == 0 {
		return st
	}
	sort.Ints(nums)
	sum := 0
	for _, n := range nums {
		sum += n
	}
	avg := float64(sum) / float64(st.Count)
	lo, hi := nums[0], nums[len(nums)-1]
	spread := hi - lo
	med := float64(nums[st.Count/2])
	if st.Count%2 == 0 {
		med = float64(nums[st.Count/2-1]+nums[st.Count/2]) / 2
	}
	st.Average, st.Median, st.Low, st.High, st.Spread = &avg, &med, &lo, &hi, &spread
	st.Consensus = lo == hi
	sug := nearestCard(avg)
	if st.Consensus {
		sug = lo
	}
	st.Suggested = &sug
	return st
}

// nearestCard returns the deck value closest to x; ties go to the larger card.
func nearestCard(x float64) int {
	best := Deck[0]
	for _, c := range Deck {
		if abs(float64(c)-x) <= abs(float64(best)-x) {
			best = c
		}
	}
	return best
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
