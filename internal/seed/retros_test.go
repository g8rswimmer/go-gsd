package seed

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/g8rswimmer/go-gsd/internal/domain"
	"github.com/g8rswimmer/go-gsd/internal/store"
)

// The Platform Ops project is the history the retro trends are drawn from.
func TestRetroDemoHistory(t *testing.T) {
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
	slug := fmt.Sprintf("seed-retro-%d", time.Now().UnixNano())
	org, err := st.EnsureOrg(ctx, slug, slug)
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, st, org, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}

	ops, err := st.ProjectByKey(ctx, org, "OPS")
	if err != nil {
		t.Fatal(err)
	}
	tr, err := st.RetroTrends(ctx, org, ops.ID, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Retros) != 3 {
		t.Fatalf("%d retros, want 3", len(tr.Retros))
	}
	wantPulse := []float64{10.0 / 3, 11.0 / 3, 13.0 / 3}
	wantDone := []int{1, 2, 0}
	wantLate := []int{1, 0, 0}
	for i, r := range tr.Retros {
		if r.State != domain.RetroClosed || r.Pulse == nil || *r.Pulse < wantPulse[i]-0.001 || *r.Pulse > wantPulse[i]+0.001 ||
			r.Actions.Done != wantDone[i] || r.Actions.DoneLate != wantLate[i] || r.Actions.Overdue != 0 || r.SayDo == nil {
			t.Errorf("retro %d = %+v", i+1, r)
		}
	}
	if f := tr.FollowThrough; f.Total != 8 || f.Done != 3 || f.DoneLate != 1 || f.Open != 4 || f.Overdue != 0 {
		t.Errorf("follow-through = %+v, want 8 actions: 3 done, 1 late, 4 open", f)
	}
	if len(tr.Themes) != 3 || tr.Themes[0].Retros != 3 || tr.Themes[0].Text != "The review rota is working" || tr.Themes[0].Column != "keep" {
		t.Errorf("themes = %+v", tr.Themes)
	}
	// Mobile App has none, so the retro demos start one there.
	app, err := st.ProjectByKey(ctx, org, "APP")
	if err != nil {
		t.Fatal(err)
	}
	if rs, _ := st.ListRetros(ctx, org, app.ID); len(rs) != 0 {
		t.Errorf("Mobile App has %d retros; the retro demos start the first", len(rs))
	}
}
