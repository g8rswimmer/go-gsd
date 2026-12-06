package domain

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseTicketKey(t *testing.T) {
	tests := []struct {
		in      string
		key     string
		num     int64
		wantErr bool
	}{
		{"GSD-42", "GSD", 42, false},
		{"A1-1", "A1", 1, false},
		{"GSD-0", "", 0, true},
		{"GSD-", "", 0, true},
		{"gsd-1", "", 0, true},
		{"G-1", "", 0, true},
		{"GSD-01", "", 0, true},
		{"GSD-1-2", "", 0, true},
		{"", "", 0, true},
	}
	for _, tt := range tests {
		key, num, err := ParseTicketKey(tt.in)
		if (err != nil) != tt.wantErr || key != tt.key || num != tt.num {
			t.Errorf("ParseTicketKey(%q) = %q, %d, %v", tt.in, key, num, err)
		}
	}
}

func TestValidProjectKey(t *testing.T) {
	for k, want := range map[string]bool{"GSD": true, "WEB2": true, "AB": true, "A": false, "gsd": false, "1AB": false, "ABCDEFGHIJK": false, "AB-C": false} {
		if got := ValidProjectKey(k); got != want {
			t.Errorf("ValidProjectKey(%q) = %v, want %v", k, got, want)
		}
	}
}

func TestNormalizeLabels(t *testing.T) {
	got, err := NormalizeLabels([]string{" Bug ", "backend", "bug"})
	if err != nil || !reflect.DeepEqual(got, []string{"backend", "bug"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := NormalizeLabels([]string{" "}); err == nil {
		t.Error("empty label accepted")
	}
	if _, err := NormalizeLabels([]string{strings.Repeat("x", MaxLabelLen+1)}); err == nil {
		t.Error("long label accepted")
	}
	many := make([]string, MaxLabels+1)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	if _, err := NormalizeLabels(many); err == nil {
		t.Error("too many labels accepted")
	}
}

func TestValidate(t *testing.T) {
	if ValidateTitle("  ") == nil || ValidateTitle(strings.Repeat("x", MaxTitleLen+1)) == nil || ValidateTitle("ok") != nil {
		t.Error("ValidateTitle")
	}
	if ValidatePoints(-1) == nil || ValidatePoints(MaxPoints+1) == nil || ValidatePoints(5) != nil {
		t.Error("ValidatePoints")
	}
	if !ValidEmail("a@b.co") || ValidEmail("nope") || ValidEmail("a b@c.d") {
		t.Error("ValidEmail")
	}
}

func TestOptionalJSON(t *testing.T) {
	var p struct {
		A Optional[int]    `json:"a"`
		B Optional[string] `json:"b"`
		C Optional[int]    `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a": null, "b": "x"}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.A.Set || p.A.Valid {
		t.Errorf("null: %+v", p.A)
	}
	if !p.B.Set || !p.B.Valid || p.B.Value != "x" {
		t.Errorf("value: %+v", p.B)
	}
	if p.C.Set {
		t.Errorf("absent should not be Set: %+v", p.C)
	}
}

func TestDefaultWorkflowHasEachCategory(t *testing.T) {
	seen := map[StatusCategory]bool{}
	for _, s := range DefaultWorkflow {
		seen[s.Category] = true
	}
	if !seen[CategoryTodo] || !seen[CategoryInProgress] || !seen[CategoryDone] {
		t.Fatalf("categories = %v", seen)
	}
}
