package seed

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

func TestIntegrationsDemoData(t *testing.T) {
	url := os.Getenv("GSD_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GSD_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	slug := fmt.Sprintf("int-%d", time.Now().UnixNano())
	orgID, err := st.EnsureOrg(ctx, slug, slug)
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, st, orgID, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}

	// Pull-request rules: GSD moves on open and merge; WEB waits for every PR and reopens.
	for key, want := range map[string]struct {
		merged      string
		all, reopen bool
	}{"GSD": {"Done", false, false}, "WEB": {"QA/Testing", true, true}} {
		p, err := st.ProjectByKey(ctx, orgID, key)
		if err != nil {
			t.Fatal(err)
		}
		wf, _ := st.GetWorkflow(ctx, p.ID)
		name := func(id *int64) string {
			for _, s := range wf.Statuses {
				if id != nil && s.ID == *id {
					return s.Name
				}
			}
			return ""
		}
		r, err := st.GitHubRules(ctx, p.ID)
		if err != nil || !r.Configured || name(r.OnOpenedStatusID) != "Code Review" || name(r.OnMergedStatusID) != want.merged ||
			r.CloseWhenAllMerged != want.all || r.ReopenOnNewPR != want.reopen {
			t.Errorf("%s rules = %+v (%v)", key, r, err)
		}
	}

	// Linked work on GSD.
	gsd, _ := st.ProjectByKey(ctx, orgID, "GSD")
	for number, want := range map[int64][]string{
		2:  {"pull_request merged"},
		3:  {"pull_request open"},
		10: {"pull_request open"},
		12: {"branch active", "commit active"},
	} {
		links, err := st.ListLinks(ctx, gsd.ID, number)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range links {
			got = append(got, l.Kind+" "+l.State)
		}
		if len(got) != len(want) {
			t.Errorf("GSD-%d links = %v, want %v", number, got, want)
			continue
		}
		for _, w := range want {
			found := false
			for _, g := range got {
				found = found || g == w
			}
			if !found {
				t.Errorf("GSD-%d links = %v, want %q among them", number, got, w)
			}
		}
	}

	// Notifications: assignments from the seeding, and Bob's mention of Carol and Alice.
	for email, mentioned := range map[string]bool{ContributorEmail: true, AdminEmail: true, MaintainerEmail: false, ViewerEmail: false} {
		u, _, err := st.UserForLogin(ctx, orgID, email)
		if err != nil {
			t.Fatal(err)
		}
		ns, err := st.ListNotifications(ctx, u.ID, false, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		var got bool
		for _, n := range ns {
			if n.Type == domain.NotifyMentioned && n.Ticket != nil && n.Ticket.Key == "GSD-3" && n.Actor != nil && n.Actor.Name == "Bob Maintainer" && strings.Contains(string(n.Data), "review it") {
				got = true
			}
		}
		if got != mentioned {
			t.Errorf("%s: mentioned on GSD-3 = %v, want %v", email, got, mentioned)
		}
	}
	// The inbox starts small and deliberate, not with one notification per seeded ticket.
	for email, want := range map[string]int{ContributorEmail: 1, AdminEmail: 1, MaintainerEmail: 2, ViewerEmail: 0} {
		u, _, _ := st.UserForLogin(ctx, orgID, email)
		if n, _ := st.UnreadCount(ctx, u.ID); n != want {
			t.Errorf("%s has %d unread notifications, want %d", email, n, want)
		}
	}

	// The GitHub account exists and is not a person.
	bot, err := st.SystemUser(ctx, orgID, store.SystemGitHub)
	if err != nil || bot.Name != "GitHub" {
		t.Fatalf("bot = %+v %v", bot, err)
	}
	users, _ := st.ListUsers(ctx, orgID, false)
	for _, u := range users {
		if u.ID == bot.ID {
			t.Error("the GitHub account is listed among the people")
		}
	}

	// The demo intake token works.
	h := sha256.Sum256([]byte(DemoIntakeToken))
	if _, _, _, name, err := st.AuthenticateIntake(ctx, h[:]); err != nil || name != "demo" {
		t.Errorf("the demo intake token does not work: %q %v", name, err)
	}
}
