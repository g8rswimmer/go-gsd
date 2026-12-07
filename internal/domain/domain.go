// Package domain holds the core types and validation rules shared by the
// store and the HTTP layer. It has no I/O.
package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Role is a user's organization-level role.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// ProjectRole is a user's role within one project. A user with no project
// role is an implicit read-only viewer.
type ProjectRole string

const (
	ProjectContributor ProjectRole = "contributor"
	ProjectMaintainer  ProjectRole = "maintainer"
	ProjectAdmin       ProjectRole = "project_admin"
)

// Valid reports whether r is a known project role.
func (r ProjectRole) Valid() bool {
	return r == ProjectContributor || r == ProjectMaintainer || r == ProjectAdmin
}

// TicketType is the kind of ticket.
type TicketType string

const (
	TypeEpic    TicketType = "epic"
	TypeStory   TicketType = "story"
	TypeTask    TicketType = "task"
	TypeBug     TicketType = "bug"
	TypeSubtask TicketType = "sub-task"
)

// Valid reports whether t is a known ticket type.
func (t TicketType) Valid() bool {
	switch t {
	case TypeEpic, TypeStory, TypeTask, TypeBug, TypeSubtask:
		return true
	}
	return false
}

// Priority is a ticket's priority.
type Priority string

const (
	PriorityLowest  Priority = "lowest"
	PriorityLow     Priority = "low"
	PriorityMedium  Priority = "medium"
	PriorityHigh    Priority = "high"
	PriorityHighest Priority = "highest"
)

// Valid reports whether p is a known priority.
func (p Priority) Valid() bool {
	switch p {
	case PriorityLowest, PriorityLow, PriorityMedium, PriorityHigh, PriorityHighest:
		return true
	}
	return false
}

// StatusCategory groups statuses for metrics, as in Jira.
type StatusCategory string

const (
	CategoryTodo       StatusCategory = "todo"
	CategoryInProgress StatusCategory = "in_progress"
	CategoryDone       StatusCategory = "done"
)

// StatusSpec describes a status in a workflow definition.
type StatusSpec struct {
	Name     string
	Category StatusCategory
}

// DefaultWorkflow is the workflow every new project starts with.
var DefaultWorkflow = []StatusSpec{
	{"Backlog", CategoryTodo},
	{"To Do", CategoryTodo},
	{"In Progress", CategoryInProgress},
	{"Code Review", CategoryInProgress},
	{"QA/Testing", CategoryInProgress},
	{"Done", CategoryDone},
}

// Event types recorded in a ticket's history.
const (
	EventCreated       = "created"
	EventFieldChanged  = "field_changed"
	EventStatusChanged = "status_changed"
	EventCommentAdded  = "comment_added"
)

// UserRef is a compact reference to a user.
type UserRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// User is an account.
type User struct {
	ID        int64     `json:"id"`
	OrgID     int64     `json:"-"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// Team is a group of users.
type Team struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Members   []UserRef `json:"members"`
	CreatedAt time.Time `json:"created_at"`
}

// Project contains tickets and owns one workflow.
type Project struct {
	ID        int64     `json:"id"`
	OrgID     int64     `json:"-"`
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	TeamID    *int64    `json:"team_id"`
	CreatedAt time.Time `json:"created_at"`
}

// ProjectMember is a user's explicit role in a project.
type ProjectMember struct {
	User  UserRef     `json:"user"`
	Email string      `json:"email"`
	Role  ProjectRole `json:"role"`
}

// Status is one step in a project's workflow. A global-target status can be
// reached from any other status; otherwise a transition must allow the move.
type Status struct {
	ID             int64          `json:"id"`
	Name           string         `json:"name"`
	Category       StatusCategory `json:"category"`
	Position       int            `json:"position"`
	IsGlobalTarget bool           `json:"is_global_target"`
}

// Transition allows moving a ticket from one status directly to another.
type Transition struct {
	From int64 `json:"from_status_id"`
	To   int64 `json:"to_status_id"`
}

// Workflow is a project's statuses (in order) and explicit transitions.
type Workflow struct {
	Statuses    []Status     `json:"statuses"`
	Transitions []Transition `json:"transitions"`
}

// Allows reports whether a ticket may move from one status to another.
func (w Workflow) Allows(from, to int64) bool {
	if from == to {
		return true
	}
	for _, s := range w.Statuses {
		if s.ID == to && s.IsGlobalTarget {
			return true
		}
	}
	for _, t := range w.Transitions {
		if t.From == from && t.To == to {
			return true
		}
	}
	return false
}

// StatusRef is a compact status reference embedded in tickets.
type StatusRef struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Category StatusCategory `json:"category"`
}

// TeamRef is a compact reference to a team.
type TeamRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ComponentRef is a compact component reference embedded in tickets.
type ComponentRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Component groups tickets and names the team that owns them.
type Component struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	OwnerTeam *TeamRef  `json:"owner_team"`
	CreatedAt time.Time `json:"created_at"`
}

// ChecklistItem is one guided step on a ticket.
type ChecklistItem struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// Template pre-fills new tickets of one type (FR-48).
type Template struct {
	Type      TicketType `json:"type"`
	Body      string     `json:"body"`
	Checklist []string   `json:"checklist"`
}

// Ticket is a unit of work. Team is the owner of the ticket's component, so it
// follows the component automatically. StatusSince is when the ticket entered
// its current status.
type Ticket struct {
	ID          int64           `json:"id"`
	Key         string          `json:"key"`
	ProjectKey  string          `json:"project_key"`
	Number      int64           `json:"number"`
	Type        TicketType      `json:"type"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Priority    Priority        `json:"priority"`
	Status      StatusRef       `json:"status"`
	Assignee    *UserRef        `json:"assignee"`
	Reporter    UserRef         `json:"reporter"`
	ParentKey   *string         `json:"parent_key"`
	Points      *int            `json:"points"`
	Labels      []string        `json:"labels"`
	DueDate     *string         `json:"due_date"`
	Component   *ComponentRef   `json:"component"`
	Team        *TeamRef        `json:"team"`
	Checklist   []ChecklistItem `json:"checklist"`
	StatusSince time.Time       `json:"status_since"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	ResolvedAt  *time.Time      `json:"resolved_at"`
}

// Comment is a comment on a ticket.
type Comment struct {
	ID        int64     `json:"id"`
	Author    UserRef   `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Event is one entry in a ticket's append-only history. For field_changed,
// Field names the field and Old/New hold text values (assignee values are user
// ids). For status_changed, From/To carry the statuses; From is nil for a
// ticket's initial status.
type Event struct {
	ID    int64      `json:"id"`
	Actor UserRef    `json:"actor"`
	Type  string     `json:"type"`
	Field string     `json:"field,omitempty"`
	Old   string     `json:"old_value,omitempty"`
	New   string     `json:"new_value,omitempty"`
	From  *StatusRef `json:"from_status,omitempty"`
	To    *StatusRef `json:"to_status,omitempty"`
	At    time.Time  `json:"at"`
}

// Optional distinguishes an absent JSON field (Set false) from null (Set true,
// Valid false) and a value (Set and Valid true), which PATCH needs.
type Optional[T any] struct {
	Set   bool
	Valid bool
	Value T
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Valid = false
		return nil
	}
	o.Valid = true
	return json.Unmarshal(b, &o.Value)
}

var (
	projectKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
	ticketKeyRe  = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-([1-9][0-9]{0,17})$`)
)

// ValidProjectKey reports whether k is 2-10 uppercase letters/digits starting with a letter.
func ValidProjectKey(k string) bool { return projectKeyRe.MatchString(k) }

// ParseTicketKey splits "GSD-42" into its project key and number.
func ParseTicketKey(s string) (projectKey string, number int64, err error) {
	m := ticketKeyRe.FindStringSubmatch(s)
	if m == nil {
		return "", 0, fmt.Errorf("invalid ticket key %q", s)
	}
	n, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("invalid ticket key %q", s)
	}
	return m[1], n, nil
}

// FormatTicketKey is the inverse of ParseTicketKey.
func FormatTicketKey(projectKey string, number int64) string {
	return projectKey + "-" + strconv.FormatInt(number, 10)
}

// Limits on user-supplied text.
const (
	MaxTitleLen   = 255
	MaxNameLen    = 100
	MaxBodyLen    = 20000
	MaxLabelLen   = 50
	MaxLabels     = 20
	MaxPoints     = 1000
	MinPasswordLn = 12
)

// ValidateTitle checks a ticket title.
func ValidateTitle(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("title is required")
	}
	if utf8.RuneCountInString(s) > MaxTitleLen {
		return fmt.Errorf("title must be at most %d characters", MaxTitleLen)
	}
	return nil
}

// ValidateName checks a user, team, or project name.
func ValidateName(field, s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("%s is required", field)
	}
	if utf8.RuneCountInString(s) > MaxNameLen {
		return fmt.Errorf("%s must be at most %d characters", field, MaxNameLen)
	}
	return nil
}

// ValidateText checks a free-text body (description or comment).
func ValidateText(field, s string) error {
	if utf8.RuneCountInString(s) > MaxBodyLen {
		return fmt.Errorf("%s must be at most %d characters", field, MaxBodyLen)
	}
	return nil
}

// ValidatePoints checks story points.
func ValidatePoints(p int) error {
	if p < 0 || p > MaxPoints {
		return fmt.Errorf("points must be between 0 and %d", MaxPoints)
	}
	return nil
}

// NormalizeLabels lowercases, trims, de-duplicates, and sorts labels.
func NormalizeLabels(in []string) ([]string, error) {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, l := range in {
		l = strings.ToLower(strings.TrimSpace(l))
		if l == "" {
			return nil, fmt.Errorf("labels must not be empty")
		}
		if utf8.RuneCountInString(l) > MaxLabelLen {
			return nil, fmt.Errorf("label %q exceeds %d characters", l, MaxLabelLen)
		}
		if _, ok := seen[l]; ok {
			continue
		}
		seen[l] = struct{}{}
		out = append(out, l)
	}
	if len(out) > MaxLabels {
		return nil, fmt.Errorf("at most %d labels are allowed", MaxLabels)
	}
	sort.Strings(out)
	return out, nil
}

// NormalizeEmail lowercases and trims an email address.
func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// ValidEmail is a deliberately loose syntax check.
func ValidEmail(s string) bool { return len(s) <= 254 && emailRe.MatchString(s) }

// Board kinds.
const (
	BoardKanban = "kanban"
	BoardScrum  = "scrum"
)

// BoardColumn maps one or more statuses to a column. WIPLimit is advisory.
type BoardColumn struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Position  int     `json:"position"`
	WIPLimit  *int    `json:"wip_limit"`
	StatusIDs []int64 `json:"status_ids"`
}

// Board is a view of a project's tickets by status. Statuses mapped to no
// column make up the board's backlog.
type Board struct {
	ID         int64         `json:"id"`
	ProjectID  int64         `json:"-"`
	ProjectKey string        `json:"project_key"`
	Name       string        `json:"name"`
	Type       string        `json:"type"`
	Columns    []BoardColumn `json:"columns"`
}

// BoardColumnView is a column with its cards. WIPCount counts every ticket in
// the column's statuses regardless of filters; Total counts the tickets that
// match the current filters (of which Tickets holds the first page).
type BoardColumnView struct {
	BoardColumn
	WIPCount    int      `json:"wip_count"`
	WIPExceeded bool     `json:"wip_exceeded"`
	Total       int      `json:"total"`
	Tickets     []Ticket `json:"tickets"`
}

// BoardView is everything the board page renders.
type BoardView struct {
	Board        Board             `json:"board"`
	Columns      []BoardColumnView `json:"columns"`
	BacklogCount int               `json:"backlog_count"`
}

// SavedFilter is a named set of ticket filter parameters.
type SavedFilter struct {
	ID     int64             `json:"id"`
	Name   string            `json:"name"`
	Shared bool              `json:"shared"`
	Owner  UserRef           `json:"owner"`
	Mine   bool              `json:"mine"`
	Params map[string]string `json:"params"`
}

// Limits for Phase 2 inputs.
const (
	MaxStatuses       = 50
	MaxColumns        = 20
	MaxWIPLimit       = 999
	MaxChecklistItems = 50
	MaxChecklistText  = 200
	MaxFilterParams   = 12
	MaxFilterValueLen = 200
)

// ValidateDueDate parses a calendar date in YYYY-MM-DD form.
func ValidateDueDate(s string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("due_date must be a date like 2026-12-31")
	}
	return d, nil
}

// ValidateStatusCategory checks a workflow status category.
func ValidateStatusCategory(c StatusCategory) error {
	switch c {
	case CategoryTodo, CategoryInProgress, CategoryDone:
		return nil
	}
	return fmt.Errorf("category must be todo, in_progress, or done")
}

// ValidateChecklistText checks one checklist step.
func ValidateChecklistText(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("checklist text is required")
	}
	if utf8.RuneCountInString(s) > MaxChecklistText {
		return fmt.Errorf("checklist text must be at most %d characters", MaxChecklistText)
	}
	return nil
}

// NormalizeChecklist trims steps, drops blanks, and enforces limits.
func NormalizeChecklist(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if err := ValidateChecklistText(t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if len(out) > MaxChecklistItems {
		return nil, fmt.Errorf("at most %d checklist items are allowed", MaxChecklistItems)
	}
	return out, nil
}

// FilterParamKeys are the ticket filter parameters a saved filter may hold.
var FilterParamKeys = map[string]bool{
	"q": true, "status_id": true, "assignee_id": true, "type": true, "label": true,
	"component_id": true, "team_id": true, "epic": true, "due": true, "resolved": true,
}

// ValidateFilterParams checks a saved filter's parameters.
func ValidateFilterParams(p map[string]string) error {
	if len(p) == 0 {
		return fmt.Errorf("a saved filter needs at least one criterion")
	}
	if len(p) > MaxFilterParams {
		return fmt.Errorf("too many filter criteria")
	}
	for k, v := range p {
		if !FilterParamKeys[k] {
			return fmt.Errorf("unknown filter criterion %q", k)
		}
		if v == "" || utf8.RuneCountInString(v) > MaxFilterValueLen {
			return fmt.Errorf("filter criterion %q must be 1-%d characters", k, MaxFilterValueLen)
		}
	}
	return nil
}
