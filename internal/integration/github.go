package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

const (
	maxCommits   = 20   // commits per push that are looked at
	maxBodyScan  = 2000 // characters of a pull request description searched for keys
	maxTitleLen  = 255
	maxExternals = 25 // tickets one pull request or push may touch
)

// LinkResult is a link the webhook recorded.
type LinkResult struct {
	Ticket  string `json:"ticket"`
	Kind    string `json:"kind"`
	Ref     string `json:"ref"`
	State   string `json:"state"`
	Changed bool   `json:"changed"`
}

// Action is something the webhook did to a ticket, or chose not to.
type Action struct {
	Ticket string `json:"ticket"`
	Action string `json:"action"` // moved, reopened, or skipped
	To     string `json:"to,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// Result is what a webhook delivery did, returned to GitHub so a delivery log
// there explains itself.
type Result struct {
	Event   string       `json:"event"`
	Ignored string       `json:"ignored,omitempty"`
	Links   []LinkResult `json:"links"`
	Actions []Action     `json:"actions"`
}

// GitHub applies GitHub webhook deliveries to tickets.
type GitHub struct {
	Store  *store.Store
	OrgID  int64
	Logger *slog.Logger
}

type repository struct {
	FullName string `json:"full_name"`
}

type pullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	URL    string `json:"html_url"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	Merged bool   `json:"merged"`
	Head   struct {
		Ref string `json:"ref"`
	} `json:"head"`
	User struct {
		Login string `json:"login"`
	} `json:"user"`
}

type pullRequestEvent struct {
	Action      string      `json:"action"`
	PullRequest pullRequest `json:"pull_request"`
	Repository  repository  `json:"repository"`
}

type commit struct {
	ID      string `json:"id"`
	Message string `json:"message"`
	URL     string `json:"url"`
	Author  struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	} `json:"author"`
}

type pushEvent struct {
	Ref        string     `json:"ref"`
	Deleted    bool       `json:"deleted"`
	Commits    []commit   `json:"commits"`
	Repository repository `json:"repository"`
	Sender     struct {
		Login string `json:"login"`
	} `json:"sender"`
}

type branchEvent struct {
	Ref        string     `json:"ref"`
	RefType    string     `json:"ref_type"`
	Repository repository `json:"repository"`
	Sender     struct {
		Login string `json:"login"`
	} `json:"sender"`
}

// ErrBadPayload means the delivery could not be understood.
var ErrBadPayload = errors.New("could not read the webhook payload")

// Handle applies one delivery. event is GitHub's X-GitHub-Event header.
func (g *GitHub) Handle(ctx context.Context, event string, body []byte) (Result, error) {
	res := Result{Event: event, Links: []LinkResult{}, Actions: []Action{}}
	bot, err := g.Store.SystemUser(ctx, g.OrgID, store.SystemGitHub)
	if err != nil {
		return res, err
	}
	switch event {
	case "ping":
		res.Ignored = "pong"
		return res, nil
	case "pull_request":
		var e pullRequestEvent
		if err := json.Unmarshal(body, &e); err != nil || e.PullRequest.Number == 0 {
			return res, fmt.Errorf("%w: pull_request", ErrBadPayload)
		}
		return res, g.pullRequest(ctx, bot, e, &res)
	case "push":
		var e pushEvent
		if err := json.Unmarshal(body, &e); err != nil || e.Repository.FullName == "" {
			return res, fmt.Errorf("%w: push", ErrBadPayload)
		}
		return res, g.push(ctx, bot, e, &res)
	case "create", "delete":
		var e branchEvent
		if err := json.Unmarshal(body, &e); err != nil || e.Repository.FullName == "" {
			return res, fmt.Errorf("%w: %s", ErrBadPayload, event)
		}
		if e.RefType != "branch" {
			res.Ignored = "not a branch"
			return res, nil
		}
		return res, g.branch(ctx, bot, e.Repository.FullName, e.Ref, event == "delete", e.Sender.Login, &res)
	}
	res.Ignored = "event type " + event + " is not used"
	return res, nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return clip(line, maxTitleLen)
}

func prState(p pullRequest) string {
	switch {
	case p.State == "closed" && p.Merged:
		return domain.LinkMerged
	case p.State == "closed":
		return domain.LinkClosed
	case p.Draft:
		return domain.LinkDraft
	}
	return domain.LinkOpen
}

func (g *GitHub) pullRequest(ctx context.Context, bot domain.User, e pullRequestEvent, res *Result) error {
	pr := e.PullRequest
	text := pr.Head.Ref + "\n" + pr.Title + "\n" + clip(pr.Body, maxBodyScan)
	tickets, err := g.Store.TicketsByKeys(ctx, g.OrgID, domain.TicketKeys(text))
	if err != nil {
		return err
	}
	if len(tickets) == 0 {
		res.Ignored = "no ticket is named in the branch, title, or description"
		return nil
	}
	if len(tickets) > maxExternals {
		tickets = tickets[:maxExternals]
	}
	ext := fmt.Sprintf("%s#%d", e.Repository.FullName, pr.Number)
	for _, t := range tickets {
		change, err := g.Store.UpsertLink(ctx, g.OrgID, t.ID, bot.ID, store.LinkInput{
			Kind: domain.LinkPullRequest, ExternalID: ext, Repo: e.Repository.FullName,
			Title: clip(pr.Title, maxTitleLen), URL: pr.URL, State: prState(pr), Author: pr.User.Login,
		})
		if err != nil {
			return err
		}
		res.Links = append(res.Links, LinkResult{Ticket: t.Key, Kind: domain.LinkPullRequest, Ref: ext, State: change.Link.State, Changed: change.Changed()})
		if change.Changed() {
			g.applyRules(ctx, bot, t, change, res)
		}
	}
	return nil
}

// applyRules does what the project asked for when a pull request reaches a new
// state (FR-37, FR-47). A project with no rules only records links.
func (g *GitHub) applyRules(ctx context.Context, bot domain.User, t store.TicketRef, change store.LinkChange, res *Result) {
	skip := func(reason string) {
		res.Actions = append(res.Actions, Action{Ticket: t.Key, Action: "skipped", Reason: reason})
	}
	rules, err := g.Store.GitHubRules(ctx, t.ProjectID)
	if err != nil {
		g.Logger.Error("github rules", "ticket", t.Key, "err", err)
		return
	}
	if !rules.Configured {
		return
	}
	move := func(target *int64, label string) {
		if target == nil {
			return
		}
		name, err := g.statusName(ctx, t.ProjectID, *target)
		if err != nil {
			g.Logger.Error("github rules", "ticket", t.Key, "err", err)
			return
		}
		if _, err := g.Store.TransitionTicket(ctx, t.ProjectID, t.Number, bot.ID, *target); err != nil {
			var blocked *store.TransitionError
			if errors.As(err, &blocked) {
				skip(blocked.Error())
				return
			}
			g.Logger.Error("github transition", "ticket", t.Key, "err", err)
			return
		}
		res.Actions = append(res.Actions, Action{Ticket: t.Key, Action: label, To: name})
	}

	switch change.Link.State {
	case domain.LinkOpen:
		if t.Resolved {
			if !rules.ReopenOnNewPR || rules.OnOpenedStatusID == nil {
				return
			}
			byBot, err := g.Store.ClosedByAutomation(ctx, t.ID, bot.ID)
			if err != nil || !byBot {
				skip("the ticket was finished by a person, so it stays finished")
				return
			}
			move(rules.OnOpenedStatusID, "reopened")
			return
		}
		if rules.OnOpenedStatusID == nil {
			return
		}
		// Only ever forward: an opened pull request does not pull a ticket back
		// from Code Review to In Progress.
		cur, _, err1 := g.Store.StatusPosition(ctx, t.StatusID)
		want, _, err2 := g.Store.StatusPosition(ctx, *rules.OnOpenedStatusID)
		if err1 != nil || err2 != nil {
			return
		}
		if want <= cur {
			return
		}
		move(rules.OnOpenedStatusID, "moved")
	case domain.LinkMerged:
		if rules.OnMergedStatusID == nil || t.Resolved {
			return
		}
		if rules.CloseWhenAllMerged {
			if n, err := g.Store.OtherOpenPullRequests(ctx, t.ID, change.Link.ExternalID); err == nil && n > 0 {
				skip(fmt.Sprintf("%d other pull request(s) are still open", n))
				return
			}
		}
		move(rules.OnMergedStatusID, "moved")
	}
}

func (g *GitHub) statusName(ctx context.Context, projectID, statusID int64) (string, error) {
	wf, err := g.Store.GetWorkflow(ctx, projectID)
	if err != nil {
		return "", err
	}
	for _, s := range wf.Statuses {
		if s.ID == statusID {
			return s.Name, nil
		}
	}
	return "", store.ErrNotFound
}

func (g *GitHub) push(ctx context.Context, bot domain.User, e pushEvent, res *Result) error {
	branch, isBranch := strings.CutPrefix(e.Ref, "refs/heads/")
	if !isBranch {
		res.Ignored = "not a branch"
		return nil
	}
	if err := g.branch(ctx, bot, e.Repository.FullName, branch, e.Deleted, e.Sender.Login, res); err != nil {
		return err
	}
	commits := e.Commits
	if len(commits) > maxCommits {
		commits = commits[:maxCommits]
	}
	for _, c := range commits {
		tickets, err := g.Store.TicketsByKeys(ctx, g.OrgID, domain.TicketKeys(c.Message))
		if err != nil {
			return err
		}
		sha := clip(c.ID, 7)
		author := c.Author.Username
		if author == "" {
			author = c.Author.Name
		}
		for _, t := range tickets {
			ext := e.Repository.FullName + "@" + sha
			change, err := g.Store.UpsertLink(ctx, g.OrgID, t.ID, bot.ID, store.LinkInput{
				Kind: domain.LinkCommit, ExternalID: ext, Repo: e.Repository.FullName,
				Title: firstLine(c.Message), URL: c.URL, State: domain.LinkActive, Author: author,
			})
			if err != nil {
				return err
			}
			res.Links = append(res.Links, LinkResult{Ticket: t.Key, Kind: domain.LinkCommit, Ref: ext, State: change.Link.State, Changed: change.Changed()})
		}
	}
	if len(res.Links) == 0 && res.Ignored == "" {
		res.Ignored = "no ticket is named in the branch or the commits"
	}
	return nil
}

func (g *GitHub) branch(ctx context.Context, bot domain.User, repo, branch string, deleted bool, sender string, res *Result) error {
	tickets, err := g.Store.TicketsByKeys(ctx, g.OrgID, domain.TicketKeys(branch))
	if err != nil {
		return err
	}
	state := domain.LinkActive
	if deleted {
		state = domain.LinkDeleted
	}
	for _, t := range tickets {
		ext := repo + ":" + branch
		change, err := g.Store.UpsertLink(ctx, g.OrgID, t.ID, bot.ID, store.LinkInput{
			Kind: domain.LinkBranch, ExternalID: ext, Repo: repo, Title: branch,
			URL: "https://github.com/" + repo + "/tree/" + branch, State: state, Author: sender,
		})
		if err != nil {
			return err
		}
		res.Links = append(res.Links, LinkResult{Ticket: t.Key, Kind: domain.LinkBranch, Ref: ext, State: change.Link.State, Changed: change.Changed()})
	}
	return nil
}
