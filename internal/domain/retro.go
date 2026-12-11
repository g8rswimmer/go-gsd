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
}
