package auth

import (
	"strings"
	"testing"

	"github.com/g8rswimmer/go-gsd/internal/domain"
)

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash = %q", hash)
	}
	if !VerifyPassword("correct horse battery", hash) {
		t.Error("correct password rejected")
	}
	if VerifyPassword("wrong", hash) {
		t.Error("wrong password accepted")
	}
	other, _ := HashPassword("correct horse battery")
	if other == hash {
		t.Error("salt not random")
	}
}

func TestVerifyPasswordMalformed(t *testing.T) {
	for _, h := range []string{"", "plain", "$argon2id$v=19$m=1,t=1,p=1$$", "$bcrypt$v=19$m=1,t=1,p=1$YQ$YQ", "$argon2id$v=1$m=1,t=1,p=1$YQ$YQ"} {
		if VerifyPassword("x", h) {
			t.Errorf("malformed hash %q verified", h)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	if ValidatePassword("short", 12) == nil {
		t.Error("short password accepted")
	}
	if ValidatePassword(strings.Repeat("a", 12), 12) != nil {
		t.Error("12 chars rejected")
	}
	if ValidatePassword(strings.Repeat("a", 257), 12) == nil {
		t.Error("257 chars accepted")
	}
}

func TestSessionToken(t *testing.T) {
	tok, hash, err := NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if string(HashSessionToken(tok)) != string(hash) {
		t.Error("hash does not match token")
	}
	tok2, _, _ := NewSessionToken()
	if tok == tok2 {
		t.Error("tokens not unique")
	}
}

func TestAllowed(t *testing.T) {
	const none = domain.ProjectRole("")
	tests := []struct {
		name string
		org  domain.Role
		role domain.ProjectRole
		perm Permission
		want bool
	}{
		{"viewer cannot write", domain.RoleMember, none, PermTicketWrite, false},
		{"contributor writes", domain.RoleMember, domain.ProjectContributor, PermTicketWrite, true},
		{"contributor cannot delete", domain.RoleMember, domain.ProjectContributor, PermTicketDelete, false},
		{"maintainer deletes", domain.RoleMember, domain.ProjectMaintainer, PermTicketDelete, true},
		{"maintainer cannot manage project", domain.RoleMember, domain.ProjectMaintainer, PermProjectManage, false},
		{"project admin manages", domain.RoleMember, domain.ProjectAdmin, PermProjectManage, true},
		{"org admin without role does anything", domain.RoleAdmin, none, PermProjectManage, true},
		{"contributor cannot manage sprints", domain.RoleMember, domain.ProjectContributor, PermSprintManage, false},
		{"maintainer manages sprints", domain.RoleMember, domain.ProjectMaintainer, PermSprintManage, true},
		{"contributor cannot configure", domain.RoleMember, domain.ProjectContributor, PermConfigure, false},
		{"maintainer configures", domain.RoleMember, domain.ProjectMaintainer, PermConfigure, true},
		{"viewer cannot configure", domain.RoleMember, none, PermConfigure, false},
		{"unknown role denied", domain.RoleMember, "owner", PermTicketWrite, false},
		{"unknown permission denied", domain.RoleMember, domain.ProjectAdmin, Permission(99), false},
	}
	for _, tt := range tests {
		if got := Allowed(tt.org, tt.role, tt.perm); got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}
