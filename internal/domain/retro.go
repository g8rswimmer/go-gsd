package domain

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Retro states.
const (
	RetroCollecting = "collecting"
	RetroDiscussing = "discussing"
	RetroClosed     = "closed"
)

// How a team judges its sprint goal.
const (
	GoalMet    = "met"
	GoalPartly = "partly"
	GoalNot    = "not"
)

// ValidGoalResult reports whether r is a goal result.
func ValidGoalResult(r string) bool { return r == GoalMet || r == GoalPartly || r == GoalNot }

// Bounds and defaults of the per-project retro settings.
const (
	DefaultActionDueDays = 14
	MaxActionDueDays     = 90
	DefaultDotsPerPerson = 3
	MaxDotsPerPerson     = 10
)

// RetroSettings are a project's retro settings. The zero project has the defaults.
type RetroSettings struct {
	ActionDueDays int  `json:"action_due_days"`
	DotsPerPerson int  `json:"dots_per_person"`
	PulseEnabled  bool `json:"pulse_enabled"`
}

// DefaultRetroSettings are used until a project changes them.
func DefaultRetroSettings() RetroSettings {
	return RetroSettings{ActionDueDays: DefaultActionDueDays, DotsPerPerson: DefaultDotsPerPerson, PulseEnabled: true}
}

// ValidateRetroSettings checks the settings' bounds.
func ValidateRetroSettings(s RetroSettings) error {
	if s.ActionDueDays < 1 || s.ActionDueDays > MaxActionDueDays {
		return fmt.Errorf("action_due_days must be between 1 and %d", MaxActionDueDays)
	}
	if s.DotsPerPerson < 1 || s.DotsPerPerson > MaxDotsPerPerson {
		return fmt.Errorf("dots_per_person must be between 1 and %d", MaxDotsPerPerson)
	}
	return nil
}

// Retro is a sprint's retrospective.
type Retro struct {
	ID            int64      `json:"id"`
	Sprint        Sprint     `json:"sprint"`
	State         string     `json:"state"`
	Facilitator   UserRef    `json:"facilitator"`
	Version       int64      `json:"version"`
	DotsPerPerson int        `json:"dots_per_person"`
	GoalResult    *string    `json:"goal_result"`
	GoalNote      string     `json:"goal_note"`
	CreatedAt     time.Time  `json:"created_at"`
	RevealedAt    *time.Time `json:"revealed_at"`
	ClosedAt      *time.Time `json:"closed_at"`
}

// The columns of a retro board.
const (
	ColumnKeep  = "keep"
	ColumnStop  = "stop"
	ColumnStart = "start"
)

// RetroColumns lists the columns in the order they are shown.
var RetroColumns = []string{ColumnKeep, ColumnStop, ColumnStart}

// ValidRetroColumn reports whether c is a column of a retro board.
func ValidRetroColumn(c string) bool { return c == ColumnKeep || c == ColumnStop || c == ColumnStart }

// MaxCardLen bounds the text of a card.
const MaxCardLen = 500

// ValidateCardBody checks the text of a card.
func ValidateCardBody(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("a card needs some text")
	}
	if utf8.RuneCountInString(s) > MaxCardLen {
		return fmt.Errorf("a card must be at most %d characters", MaxCardLen)
	}
	return nil
}

// Pulse scores run from 1 to 5, and the average is shown only once this many people have answered.
const (
	MinPulseScore   = 1
	MaxPulseScore   = 5
	MinPulseAnswers = 3
)

// RepeatRef says which earlier card a card repeats.
type RepeatRef struct {
	CardID int64  `json:"card_id"`
	Body   string `json:"body"`
	Sprint string `json:"sprint"`
}

// RetroCard is a card as one viewer may see it. Before the reveal the viewer
// gets only their own cards, and no card ever carries another person's score.
type RetroCard struct {
	ID         int64      `json:"id"`
	Column     string     `json:"column"`
	Body       string     `json:"body"`
	Author     *UserRef   `json:"author"` // nil until the reveal, except on the viewer's own cards
	Mine       bool       `json:"mine"`
	MergedInto *int64     `json:"merged_into"`
	Repeat     *RepeatRef `json:"repeat_of"`
	Votes      int        `json:"votes"`   // dots on this card, shown once revealed; only a group head has any
	MyDots     int        `json:"my_dots"` // the viewer's own dots on it
	CreatedAt  time.Time  `json:"created_at"`
}

// RetroPulse is the team health pulse as one viewer sees it.
type RetroPulse struct {
	Enabled bool     `json:"enabled"`
	Answers int      `json:"answers"`
	Average *float64 `json:"average"` // nil until MinPulseAnswers people have answered
	Mine    *int     `json:"mine"`
}

// RetroBoard is what one viewer sees of a retro's cards.
type RetroBoard struct {
	State    string         `json:"state"`
	Dots     int            `json:"dots_per_person"`
	DotsLeft int            `json:"dots_left"`
	Counts   map[string]int `json:"counts"` // cards written per column, by everyone
	Cards    []RetroCard    `json:"cards"`
	Pulse    RetroPulse     `json:"pulse"`
	Viewers  []UserRef      `json:"viewers"` // people connected to the live stream right now
}

// RecommendedActions is how many actions a retro should agree. More is allowed;
// the screens just say that teams rarely finish more than this.
const RecommendedActions = 3

// RetroActionLabel marks the tickets a retro creates.
const RetroActionLabel = "retro"

// How an action stands: done on time, done after its due date, still open, or open past its due date.
const (
	ActionDone     = "done"
	ActionDoneLate = "done_late"
	ActionOpen     = "open"
	ActionOverdue  = "overdue"
)

// ActionState works out how an action ticket stands on the day today (UTC).
func ActionState(resolvedAt *time.Time, due *time.Time, today time.Time) string {
	if resolvedAt != nil {
		if due != nil && resolvedAt.UTC().Truncate(24*time.Hour).After(due.UTC().Truncate(24*time.Hour)) {
			return ActionDoneLate
		}
		return ActionDone
	}
	if due != nil && due.UTC().Truncate(24*time.Hour).Before(today.UTC().Truncate(24*time.Hour)) {
		return ActionOverdue
	}
	return ActionOpen
}

// RetroAction is an action item: its ticket as it stands now, and where it came from.
type RetroAction struct {
	Key         string     `json:"key"`
	Title       string     `json:"title"`
	Assignee    *UserRef   `json:"assignee"`
	Status      StatusRef  `json:"status"`
	DueDate     *string    `json:"due_date"`
	ResolvedAt  *time.Time `json:"resolved_at"`
	State       string     `json:"state"`
	Sprint      *string    `json:"sprint"` // the sprint the ticket is in now, if any
	FromCard    *string    `json:"from_card"`
	RetroID     int64      `json:"retro_id"`
	RetroSprint string     `json:"retro_sprint"`
	CreatedAt   time.Time  `json:"created_at"`
}

// PreviousRetro names the retro whose actions are being reviewed.
type PreviousRetro struct {
	ID     int64  `json:"id"`
	Sprint string `json:"sprint"`
	State  string `json:"state"`
}

// PreviousActions is the review at the start of a retro: what the last retro of the
// project agreed, and what is still open from the retros before it.
type PreviousActions struct {
	Retro   *PreviousRetro `json:"retro"` // nil when the project had no earlier retro
	Items   []RetroAction  `json:"items"`
	Earlier []RetroAction  `json:"earlier_open"`
}

// ActionTally counts retro actions by how they stand.
type ActionTally struct {
	Total    int `json:"total"`
	Done     int `json:"done"`
	DoneLate int `json:"done_late"`
	Open     int `json:"open"`
	Overdue  int `json:"overdue"`
}

// Add counts one action in the state ActionState returned.
func (t *ActionTally) Add(state string) {
	t.Total++
	switch state {
	case ActionDone:
		t.Done++
	case ActionDoneLate:
		t.DoneLate++
	case ActionOverdue:
		t.Overdue++
	default:
		t.Open++
	}
}

// RetroTrendRow is one retro in the project's trend, oldest first.
type RetroTrendRow struct {
	RetroID    int64       `json:"retro_id"`
	Sprint     string      `json:"sprint"`
	State      string      `json:"state"`
	GoalResult *string     `json:"goal_result"`
	Actions    ActionTally `json:"actions"`
	// Pulse is the team's average score, only once MinPulseAnswers people have
	// answered; PulseAnswers says how many did, never who.
	Pulse        *float64 `json:"pulse"`
	PulseAnswers int      `json:"pulse_answers"`
	// SayDo and CarryOver come from the data frozen when the retro closed; they
	// are nil for a retro that is still open or had nothing committed.
	SayDo     *float64 `json:"say_do"`
	CarryOver *float64 `json:"carry_over"`
}

// RetroTrends is what a project's retros show when read together.
type RetroTrends struct {
	// Retros is the most recent retros, oldest first.
	Retros []RetroTrendRow `json:"retros"`
	// FollowThrough counts every action of every retro of the project.
	FollowThrough ActionTally `json:"follow_through"`
	// Themes are the topics that came back in two or more retros.
	Themes []RecurringTheme `json:"themes"`
}

// RecurringTheme is a topic that returned; see metrics.Theme.
type RecurringTheme struct {
	Text    string   `json:"text"`
	Column  string   `json:"column"`
	Retros  int      `json:"retros"`
	Sprints []string `json:"sprints"`
}

// TrendRetros is how many retros the trend shows.
const TrendRetros = 12
