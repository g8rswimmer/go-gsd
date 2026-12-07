package seed

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// DemoIntakeToken is the intake token the demo GSD project starts with, so the
// intake API can be tried with a copy-pasted curl. It is public: it exists only
// in demo data, and a real install creates its own tokens in Settings.
const DemoIntakeToken = "gsdi_demo_token_for_local_use_only"

// loadIntegrationsDemo sets up the Phase 5 demo: pull-request rules for GSD and
// WEB, some linked work, a mention to notify someone, and an intake token.
//
// GSD moves a ticket to Code Review when a pull request opens and to Done when
// one merges. WEB, whose workflow puts QA before Done, moves it to QA/Testing
// once every linked pull request is merged, and moves a ticket the integration
// finished back to Code Review if a new pull request opens on it.
func loadIntegrationsDemo(ctx context.Context, st *store.Store, orgID int64, gsd, web domain.Project, id func(string) int64) error {
	statusIDs := func(p domain.Project) (map[string]int64, error) {
		wf, err := st.GetWorkflow(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		m := map[string]int64{}
		for _, s := range wf.Statuses {
			m[s.Name] = s.ID
		}
		return m, nil
	}
	for _, c := range []struct {
		p           domain.Project
		merged      string
		all, reopen bool
	}{{gsd, "Done", false, false}, {web, "QA/Testing", true, true}} {
		sts, err := statusIDs(c.p)
		if err != nil {
			return err
		}
		review, merged := sts["Code Review"], sts[c.merged]
		if _, err := st.SetGitHubRules(ctx, orgID, c.p.ID, domain.GitHubRules{
			OnOpenedStatusID: &review, OnMergedStatusID: &merged, CloseWhenAllMerged: c.all, ReopenOnNewPR: c.reopen,
		}); err != nil {
			return fmt.Errorf("github rules for %s: %w", c.p.Key, err)
		}
	}

	bot, err := st.SystemUser(ctx, orgID, store.SystemGitHub)
	if err != nil {
		return err
	}
	link := func(p domain.Project, number int64, in store.LinkInput) error {
		t, err := st.GetTicket(ctx, p.ID, number)
		if err != nil {
			return err
		}
		_, err = st.UpsertLink(ctx, orgID, t.ID, bot.ID, in)
		return err
	}
	pr := func(n int, title, state, author string) store.LinkInput {
		return store.LinkInput{
			Kind: domain.LinkPullRequest, ExternalID: fmt.Sprintf("acme/gsd#%d", n), Repo: "acme/gsd", Title: title,
			URL: fmt.Sprintf("https://github.com/acme/gsd/pull/%d", n), State: state, Author: author,
		}
	}
	for _, l := range []struct {
		n  int64
		in store.LinkInput
	}{
		{2, pr(28, "GSD-2: login and logout with sessions", domain.LinkMerged, "octocat")},
		{3, pr(31, "GSD-3: ticket create and edit forms", domain.LinkOpen, "hubot")},
		{10, pr(33, "GSD-10: drag and drop on the board", domain.LinkOpen, "octocat")},
		{12, store.LinkInput{Kind: domain.LinkBranch, ExternalID: "acme/gsd:feature/gsd-12-workflow-editor", Repo: "acme/gsd",
			Title: "feature/gsd-12-workflow-editor", URL: "https://github.com/acme/gsd/tree/feature/gsd-12-workflow-editor", State: domain.LinkActive, Author: "hubot"}},
		{12, store.LinkInput{Kind: domain.LinkCommit, ExternalID: "acme/gsd@4f2a9c1", Repo: "acme/gsd", Title: "GSD-12: add the status list",
			URL: "https://github.com/acme/gsd/commit/4f2a9c1", State: domain.LinkActive, Author: "hubot"}},
	} {
		if err := link(gsd, l.n, l.in); err != nil {
			return fmt.Errorf("link GSD-%d: %w", l.n, err)
		}
	}

	// A few things for the notification inbox: Bob mentions Carol and Alice, Alice gives
	// Bob a ticket and asks after another. (Carol 1, Alice 1, Bob 2, Dave none.)
	if _, err := st.AddComment(ctx, gsd.ID, 3, id(MaintainerEmail),
		"The PR is up (#31). @carol could you review it? cc @admin"); err != nil {
		return err
	}
	bob := id(MaintainerEmail)
	if _, err := st.UpdateTicket(ctx, orgID, gsd.ID, 9, id(AdminEmail),
		store.TicketPatch{AssigneeID: domain.Optional[int64]{Set: true, Valid: true, Value: bob}}, nil); err != nil {
		return err
	}
	if _, err := st.AddComment(ctx, gsd.ID, 12, id(AdminEmail), "How is the workflow editor coming along?"); err != nil {
		return err
	}

	// The intake token for GSD, created as Alice, so the intake API can be tried.
	h := sha256.Sum256([]byte(DemoIntakeToken))
	// A token works across the whole install, so a second seeded org (only the tests
	// do that) finds it already taken, which is fine.
	if _, err := st.CreateIntakeToken(ctx, orgID, gsd.ID, id(AdminEmail), "demo", h[:]); err != nil && !errors.Is(err, store.ErrConflict) {
		return fmt.Errorf("intake token: %w", err)
	}
	return nil
}
