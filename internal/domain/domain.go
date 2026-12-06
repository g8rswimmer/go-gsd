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

// Status is one step in a project's workflow.
type Status struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Category StatusCategory `json:"category"`
	Position int            `json:"position"`
}

// StatusRef is a compact status reference embedded in tickets.
type StatusRef struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Category StatusCategory `json:"category"`
}

// Ticket is a unit of work.
type Ticket struct {
	ID          int64      `json:"id"`
	Key         string     `json:"key"`
	ProjectKey  string     `json:"project_key"`
	Number      int64      `json:"number"`
	Type        TicketType `json:"type"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Priority    Priority   `json:"priority"`
	Status      StatusRef  `json:"status"`
	Assignee    *UserRef   `json:"assignee"`
	Reporter    UserRef    `json:"reporter"`
	ParentKey   *string    `json:"parent_key"`
	Points      *int       `json:"points"`
	Labels      []string   `json:"labels"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ResolvedAt  *time.Time `json:"resolved_at"`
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
