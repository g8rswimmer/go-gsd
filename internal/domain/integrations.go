package domain

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Kinds and states of linked work (FR-36).
const (
	LinkPullRequest = "pull_request"
	LinkBranch      = "branch"
	LinkCommit      = "commit"

	LinkOpen    = "open"
	LinkDraft   = "draft"
	LinkMerged  = "merged"
	LinkClosed  = "closed"
	LinkActive  = "active"  // a branch that exists
	LinkDeleted = "deleted" // a branch that was removed
)

// ExternalLink is a branch, pull request, or commit that names a ticket.
type ExternalLink struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"`
	ExternalID string    `json:"external_id"`
	Repo       string    `json:"repo"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	State      string    `json:"state"`
	Author     string    `json:"author"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// GitHubRules say what a project does when a linked pull request changes
// (FR-37, FR-47). Configured is false for a project that has never set them: it
// then only records links.
type GitHubRules struct {
	Configured         bool   `json:"configured"`
	OnOpenedStatusID   *int64 `json:"on_opened_status_id"`
	OnMergedStatusID   *int64 `json:"on_merged_status_id"`
	CloseWhenAllMerged bool   `json:"close_when_all_merged"`
	ReopenOnNewPR      bool   `json:"reopen_on_new_pr"`
}

// WebhookEvents are the names an outbound webhook can subscribe to (FR-39).
var WebhookEvents = []string{
	"ticket.created", "ticket.updated", "ticket.status_changed", "ticket.commented", "ticket.scope_changed", "ticket.linked",
}

// WebhookEventFor names the outbound event for a ticket event type, or "" if
// that type is not sent.
func WebhookEventFor(eventType string) string {
	switch eventType {
	case EventCreated:
		return "ticket.created"
	case EventFieldChanged:
		return "ticket.updated"
	case EventStatusChanged:
		return "ticket.status_changed"
	case EventCommentAdded:
		return "ticket.commented"
	case EventScopeChanged:
		return "ticket.scope_changed"
	case EventLinked:
		return "ticket.linked"
	}
	return ""
}

// WebhookEndpoint is where a project sends signed event notifications.
type WebhookEndpoint struct {
	ID        int64     `json:"id"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"` // empty means every event
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
	// Secret signs the deliveries. It is shown once, when the endpoint is created.
	Secret string `json:"secret,omitempty"`
}

// WebhookDelivery is one attempt to send an event to an endpoint.
type WebhookDelivery struct {
	ID           int64           `json:"id"`
	Event        string          `json:"event"`
	Status       string          `json:"status"` // pending, delivered, failed
	Attempts     int             `json:"attempts"`
	ResponseCode *int            `json:"response_code"`
	Error        string          `json:"error,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	DeliveredAt  *time.Time      `json:"delivered_at"`
	Payload      json.RawMessage `json:"payload,omitempty"`
}

// Notification kinds (FR-40, FR-46).
const (
	NotifyAssigned   = "assigned"
	NotifyMentioned  = "mentioned"
	NotifyCommented  = "commented"
	NotifyReminder   = "reminder"
	NotifyEscalation = "escalation"
)

// TicketBrief names a ticket in a list of notifications.
type TicketBrief struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Notification is something that happened that a person should know about.
type Notification struct {
	ID        int64           `json:"id"`
	Type      string          `json:"type"`
	Ticket    *TicketBrief    `json:"ticket"`
	Actor     *UserRef        `json:"actor"`
	Data      json.RawMessage `json:"data"`
	ReadAt    *time.Time      `json:"read_at"`
	CreatedAt time.Time       `json:"created_at"`
}

// IntakeToken lets a script create tickets in one project (FR-42).
type IntakeToken struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	// Token is the secret itself. It is shown once, when the token is created.
	Token string `json:"token,omitempty"`
}

var (
	// A candidate ticket key inside free text; the caller checks what surrounds
	// it, because Go's regexp has no lookbehind.
	keyInText   = regexp.MustCompile(`(?i)[a-z][a-z0-9]{1,9}-[0-9]{1,9}`)
	mentionText = regexp.MustCompile(`(?i)(?:^|[^a-z0-9._@-])@([a-z0-9][a-z0-9._-]{0,63})`)
)

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// TicketKeys finds the ticket keys named in text, such as a branch name, a pull
// request title, or a commit message: "feature/gsd-42-login" names GSD-42. Keys
// come back upper-cased, once each, in the order they first appear. A match is
// only a candidate: the caller checks that the ticket exists.
func TicketKeys(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range keyInText.FindAllStringIndex(text, -1) {
		if m[0] > 0 && isWordByte(text[m[0]-1]) {
			continue // inside a longer word, like "utf8-1" or "ab12-3"
		}
		key := strings.ToUpper(text[m[0]:m[1]])
		if _, _, err := ParseTicketKey(key); err != nil || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// Mentions returns the lower-cased names written as @name in a comment, once
// each. A name is the part of an email address before the @, so "@bob" reaches
// bob@example.com. An email address is not a mention.
func Mentions(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionText.FindAllStringSubmatch(body, -1) {
		name := strings.ToLower(strings.TrimRight(m[1], ".-_"))
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
