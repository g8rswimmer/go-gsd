package domain

import (
	"fmt"
	"time"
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
