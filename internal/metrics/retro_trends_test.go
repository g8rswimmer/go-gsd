package metrics

import (
	"reflect"
	"testing"
)

func ptr64(v int64) *int64 { return &v }

func TestThemes(t *testing.T) {
	cards := []ThemeCard{
		// A theme in three retros, each card marking the one before.
		{ID: 1, RetroID: 10, Order: 0, Sprint: "S1", Column: "stop", Body: "Reviews wait too long"},
		{ID: 5, RetroID: 11, Order: 1, Sprint: "S2", Column: "stop", Body: "Code review is slow", RepeatOf: ptr64(1)},
		{ID: 9, RetroID: 12, Order: 2, Sprint: "S3", Column: "start", Body: "Review within a day", RepeatOf: ptr64(5)},
		// A pair across two retros, newer than the first theme's second card.
		{ID: 2, RetroID: 10, Order: 0, Sprint: "S1", Column: "keep", Body: "Pairing"},
		{ID: 10, RetroID: 12, Order: 2, Sprint: "S3", Column: "keep", Body: "Pair more", RepeatOf: ptr64(2)},
		// Never repeated, and a repeat inside one retro: neither is a theme.
		{ID: 3, RetroID: 10, Order: 0, Sprint: "S1", Column: "keep", Body: "Lunch"},
		{ID: 6, RetroID: 11, Order: 1, Sprint: "S2", Column: "stop", Body: "Standups run long"},
		{ID: 7, RetroID: 11, Order: 1, Sprint: "S2", Column: "stop", Body: "Standups too long", RepeatOf: ptr64(6)},
		// A repeat of a card that is not among those given (its retro is not revealed).
		{ID: 11, RetroID: 12, Order: 2, Sprint: "S3", Column: "start", Body: "Orphan", RepeatOf: ptr64(999)},
	}
	got := Themes(cards)
	want := []Theme{
		{Text: "Review within a day", Column: "start", Retros: 3, Sprints: []string{"S1", "S2", "S3"}},
		{Text: "Pair more", Column: "keep", Retros: 2, Sprints: []string{"S1", "S3"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("themes =\n%+v\nwant\n%+v", got, want)
	}
	if got := Themes(nil); len(got) != 0 {
		t.Fatalf("no cards gave %v", got)
	}
}

func TestThemesJoinTwoChains(t *testing.T) {
	// Two cards in the same retro both repeat the same earlier card: one theme.
	got := Themes([]ThemeCard{
		{ID: 1, RetroID: 1, Order: 0, Sprint: "S1", Body: "a"},
		{ID: 2, RetroID: 2, Order: 1, Sprint: "S2", Body: "b", RepeatOf: ptr64(1)},
		{ID: 3, RetroID: 2, Order: 1, Sprint: "S2", Body: "c", RepeatOf: ptr64(1)},
	})
	if len(got) != 1 || got[0].Retros != 2 || got[0].Text != "c" {
		t.Fatalf("themes = %+v", got)
	}
}
