package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

const newPassword = "a-brand-new-password"

func userPath(id int64, rest string) string { return fmt.Sprintf("/api/v1/users/%d%s", id, rest) }

func (c *client) loginAs(email, password string, want int) {
	c.t.Helper()
	c.must(want, "POST", "/api/v1/auth/login", map[string]string{"email": email, "password": password})
}

func TestPeopleAdminOnly(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	member := e.login("mia@example.com", domain.RoleMember)
	other := e.user("other@example.com", domain.RoleMember)

	for _, call := range []struct {
		method, path string
		body         any
	}{
		{"PATCH", userPath(other.ID, ""), map[string]any{"name": "X"}},
		{"PUT", userPath(other.ID, "/password"), map[string]any{"password": newPassword}},
		{"POST", userPath(other.ID, "/disable"), nil},
		{"POST", userPath(other.ID, "/enable"), nil},
	} {
		member.must(http.StatusForbidden, call.method, call.path, call.body)
		if resp, _ := e.anon().do(call.method, call.path, call.body); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous = %d", call.method, call.path, resp.StatusCode)
		}
	}
	// Admins can.
	u := parse[domain.User](t, admin.must(http.StatusOK, "PATCH", userPath(other.ID, ""), map[string]any{"name": "Olive Other", "role": "admin", "email": "Olive@Example.com"}))
	if u.Name != "Olive Other" || u.Role != domain.RoleAdmin || u.Email != "olive@example.com" {
		t.Fatalf("updated = %+v", u)
	}
	// Bad input and unknown users.
	admin.must(http.StatusBadRequest, "PATCH", userPath(other.ID, ""), map[string]any{"role": "owner"})
	admin.must(http.StatusBadRequest, "PATCH", userPath(other.ID, ""), map[string]any{"email": "nope"})
	admin.must(http.StatusBadRequest, "PATCH", userPath(other.ID, ""), map[string]any{"name": "  "})
	admin.must(http.StatusNotFound, "PATCH", userPath(999999, ""), map[string]any{"name": "Ghost"})
	// An email already in use.
	admin.must(http.StatusConflict, "PATCH", userPath(other.ID, ""), map[string]any{"email": "mia@example.com"})
}

func TestDisableEndsAccess(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	bob := e.login("bob@example.com", domain.RoleMember)
	bob.must(http.StatusOK, "GET", "/api/v1/me", nil)

	got := parse[domain.User](t, admin.must(http.StatusOK, "POST", userPath(bob.User.ID, "/disable"), nil))
	if !got.Disabled {
		t.Fatalf("not disabled: %+v", got)
	}
	// The session he held is gone, he cannot sign in again, and he is not offered as an assignee.
	bob.must(http.StatusUnauthorized, "GET", "/api/v1/me", nil)
	e.anon().loginAs("bob@example.com", testPassword, http.StatusUnauthorized)
	pickers := parse[items[domain.User]](t, admin.must(http.StatusOK, "GET", "/api/v1/users", nil))
	for _, u := range pickers.Items {
		if u.ID == bob.User.ID {
			t.Fatal("a disabled user is offered in the people list")
		}
	}
	// Only an administrator can ask for the full list.
	all := parse[items[domain.User]](t, admin.must(http.StatusOK, "GET", "/api/v1/users?include_disabled=true", nil))
	found := false
	for _, u := range all.Items {
		found = found || (u.ID == bob.User.ID && u.Disabled)
	}
	if !found {
		t.Fatal("the administrator's list lacks the disabled user")
	}
	mia := e.login("mia@example.com", domain.RoleMember)
	for _, u := range parse[items[domain.User]](t, mia.must(http.StatusOK, "GET", "/api/v1/users?include_disabled=true", nil)).Items {
		if u.ID == bob.User.ID {
			t.Fatal("a member sees disabled users")
		}
	}
	// A disabled person cannot be added to a project.
	p := admin.createProject("PPL")
	admin.must(http.StatusBadRequest, "PUT", fmt.Sprintf("/api/v1/projects/%s/members/%d", p.Key, bob.User.ID), map[string]any{"role": "contributor"})

	// Enabling restores everything; history is untouched.
	admin.must(http.StatusOK, "POST", userPath(bob.User.ID, "/enable"), nil)
	e.anon().loginAs("bob@example.com", testPassword, http.StatusOK)
	// It is repeatable.
	admin.must(http.StatusOK, "POST", userPath(bob.User.ID, "/enable"), nil)
}

func TestDisabledPersonIsNotNotified(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	bob := e.user("bob@example.com", domain.RoleMember)
	p := admin.createProject("NTF")
	admin.setRole(p.Key, bob.ID, domain.ProjectContributor)
	admin.must(http.StatusOK, "POST", userPath(bob.ID, "/disable"), nil)
	n := 0
	if err := e.pool(t).QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE user_id = $1`, bob.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	// Assign a ticket to him directly (an existing assignment can outlive the account).
	tk := admin.createTicket(p.Key, map[string]any{"title": "Mentioned @bob", "type": "task", "assignee_id": bob.ID})
	_ = tk
	var after int
	if err := e.pool(t).QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE user_id = $1`, bob.ID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != n {
		t.Fatalf("a disabled person was notified: %d -> %d", n, after)
	}
}

func TestLastAdminIsProtected(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	// Alone, the administrator cannot demote or disable themself.
	admin.must(http.StatusBadRequest, "PATCH", userPath(admin.User.ID, ""), map[string]any{"role": "member"})
	admin.must(http.StatusBadRequest, "POST", userPath(admin.User.ID, "/disable"), nil)

	second := e.login("second@example.com", domain.RoleAdmin)
	// You cannot disable yourself even when another administrator exists.
	admin.must(http.StatusBadRequest, "POST", userPath(admin.User.ID, "/disable"), nil)
	// Demoting yourself is fine with a second administrator, and then the second is the last.
	admin.must(http.StatusOK, "PATCH", userPath(admin.User.ID, ""), map[string]any{"role": "member"})
	admin.must(http.StatusForbidden, "PATCH", userPath(second.User.ID, ""), map[string]any{"role": "member"})
	second.must(http.StatusBadRequest, "PATCH", userPath(second.User.ID, ""), map[string]any{"role": "member"})
	// A disabled administrator does not count: with the second one gone, the first cannot leave.
	third := e.user("third@example.com", domain.RoleAdmin)
	second.must(http.StatusOK, "POST", userPath(third.ID, "/disable"), nil)
	second.must(http.StatusBadRequest, "PATCH", userPath(second.User.ID, ""), map[string]any{"role": "member"})
}

func TestAdminPasswordReset(t *testing.T) {
	e := newEnv(t)
	admin := e.login("admin@example.com", domain.RoleAdmin)
	bob := e.login("bob@example.com", domain.RoleMember)

	admin.must(http.StatusBadRequest, "PUT", userPath(bob.User.ID, "/password"), map[string]any{"password": "short"})
	admin.must(http.StatusNotFound, "PUT", userPath(999999, "/password"), map[string]any{"password": newPassword})
	admin.must(http.StatusNoContent, "PUT", userPath(bob.User.ID, "/password"), map[string]any{"password": newPassword})

	bob.must(http.StatusUnauthorized, "GET", "/api/v1/me", nil) // the old session ended
	e.anon().loginAs("bob@example.com", testPassword, http.StatusUnauthorized)
	e.anon().loginAs("bob@example.com", newPassword, http.StatusOK)

	// An administrator resetting their own password stays signed in.
	admin.must(http.StatusNoContent, "PUT", userPath(admin.User.ID, "/password"), map[string]any{"password": newPassword})
	admin.must(http.StatusOK, "GET", "/api/v1/me", nil)
}

func TestChangeOwnPassword(t *testing.T) {
	e := newEnv(t)
	here := e.login("ann@example.com", domain.RoleMember)
	elsewhere := e.anon()
	elsewhere.loginAs("ann@example.com", testPassword, http.StatusOK)

	here.must(http.StatusForbidden, "PUT", "/api/v1/me/password", map[string]any{"current_password": "wrong-wrong-wrong", "new_password": newPassword})
	here.must(http.StatusBadRequest, "PUT", "/api/v1/me/password", map[string]any{"current_password": testPassword, "new_password": "short"})
	here.must(http.StatusNoContent, "PUT", "/api/v1/me/password", map[string]any{"current_password": testPassword, "new_password": newPassword})

	here.must(http.StatusOK, "GET", "/api/v1/me", nil)                // this session stays
	elsewhere.must(http.StatusUnauthorized, "GET", "/api/v1/me", nil) // the other ends
	e.anon().loginAs("ann@example.com", testPassword, http.StatusUnauthorized)
	e.anon().loginAs("ann@example.com", newPassword, http.StatusOK)
}

func TestUpdateOwnName(t *testing.T) {
	e := newEnv(t)
	ann := e.login("ann@example.com", domain.RoleMember)
	u := parse[domain.User](t, ann.must(http.StatusOK, "PATCH", "/api/v1/me", map[string]any{"name": "  Ann Lee "}))
	if u.Name != "Ann Lee" {
		t.Fatalf("name = %q", u.Name)
	}
	ann.must(http.StatusBadRequest, "PATCH", "/api/v1/me", map[string]any{"name": ""})
	// Only the name: a member cannot promote themself through this door.
	ann.must(http.StatusBadRequest, "PATCH", "/api/v1/me", map[string]any{"role": "admin"})
	if me := parse[domain.User](t, ann.must(http.StatusOK, "GET", "/api/v1/me", nil)); me.Role != domain.RoleMember || me.Name != "Ann Lee" {
		t.Fatalf("me = %+v", me)
	}
}
