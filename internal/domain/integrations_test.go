package domain

import (
	"reflect"
	"testing"
)

func TestTicketKeys(t *testing.T) {
	for _, c := range []struct {
		text string
		want []string
	}{
		{"feature/GSD-42-add-login", []string{"GSD-42"}},
		{"feature/gsd-42-add-login", []string{"GSD-42"}},
		{"GSD-42: fix the thing (also WEB-7, GSD-42 again)", []string{"GSD-42", "WEB-7"}},
		{"Fixes GSD-1\n\nCloses APP-12.", []string{"GSD-1", "APP-12"}},
		{"bug/gsd_42", nil},
		{"utf8-1 and UTF-8", []string{"UTF8-1", "UTF-8"}}, // key-shaped; the caller checks the project exists
		{"1gsd-5", nil},                 // glued to a digit: part of a longer word
		{"v2_GSD-9", []string{"GSD-9"}}, // an underscore separates words in a branch name
		{"x-1", nil},                    // a project key is at least two characters
		{"no keys here", nil},
		{"GSD-0 GSD-007", nil}, // ticket numbers start at 1 and have no leading zeros
		{"", nil},
	} {
		got := TicketKeys(c.text)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("TicketKeys(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestMentions(t *testing.T) {
	for _, c := range []struct {
		body string
		want []string
	}{
		{"@bob can you look?", []string{"bob"}},
		{"thanks @Carol, and @bob!", []string{"bob", "carol"}},
		{"mail bob@example.com instead", nil},
		{"@bob @bob again", []string{"bob"}},
		{"(see @dave.v)", []string{"dave.v"}},
		{"trailing dot @bob.", []string{"bob"}},
		{"no mention", nil},
		{"@", nil},
	} {
		if got := Mentions(c.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Mentions(%q) = %v, want %v", c.body, got, c.want)
		}
	}
}

func TestWebhookEventNames(t *testing.T) {
	if WebhookEventFor(EventStatusChanged) != "ticket.status_changed" || WebhookEventFor(EventDeferred) != "" {
		t.Error("event names are wrong")
	}
	for _, e := range WebhookEvents {
		found := false
		for _, typ := range []string{EventCreated, EventFieldChanged, EventStatusChanged, EventCommentAdded, EventScopeChanged, EventLinked} {
			if WebhookEventFor(typ) == e {
				found = true
			}
		}
		if !found {
			t.Errorf("%s has no ticket event behind it", e)
		}
	}
}
