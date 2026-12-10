package auth

import "github.com/g8rswimmer/go-gsd/internal/domain"

// Permission is an action within a project. Reading is not a permission:
// every authenticated user can view every project.
type Permission int

const (
	// PermTicketWrite: create and edit any ticket, comment, transition.
	PermTicketWrite Permission = iota
	// PermTicketDelete: delete tickets.
	PermTicketDelete
	// PermProjectManage: manage project membership and settings.
	PermProjectManage
	// PermSprintManage: create, edit, delete, start, and complete sprints
	// (FR-54: maintainers and up).
	PermSprintManage
	// PermConfigure: configure the project's workflow, boards, components, and
	// ticket templates (FR-65: maintainers and up).
	PermConfigure
	// PermGroomManage: create and run grooming sessions - manage the queue,
	// reveal, and accept points (maintainers and up). Voting needs PermTicketWrite.
	PermGroomManage
	// PermRetroManage: create and run a sprint's retrospective (maintainers and up).
	// Writing cards, voting, and the pulse need PermTicketWrite.
	PermRetroManage
)

// minRole is the lowest project role granting each permission.
var minRole = map[Permission]domain.ProjectRole{
	PermTicketWrite:   domain.ProjectContributor,
	PermTicketDelete:  domain.ProjectMaintainer,
	PermProjectManage: domain.ProjectAdmin,
	PermConfigure:     domain.ProjectMaintainer,
	PermSprintManage:  domain.ProjectMaintainer,
	PermGroomManage:   domain.ProjectMaintainer,
	PermRetroManage:   domain.ProjectMaintainer,
}

var roleRank = map[domain.ProjectRole]int{
	domain.ProjectContributor: 1,
	domain.ProjectMaintainer:  2,
	domain.ProjectAdmin:       3,
}

// Allowed reports whether a user with org role orgRole and project role
// projectRole (empty for no explicit role) may perform p. Org admins may do
// anything.
func Allowed(orgRole domain.Role, projectRole domain.ProjectRole, p Permission) bool {
	if orgRole == domain.RoleAdmin {
		return true
	}
	need, ok := minRole[p]
	if !ok {
		return false
	}
	have, ok := roleRank[projectRole]
	return ok && have >= roleRank[need]
}
