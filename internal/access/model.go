// Package access is the super admin API for roles (shown as Groups in the
// app), the permissions each role grants, user accounts (create, edit,
// password), which roles each user holds, and per-user allow/deny
// overrides. Every route requires the super_admin role.
// Changes reach a user's access token at their next refresh (at most 15 min).
//
// Tables: auth.roles, auth.permissions, auth.role_permissions, auth.users,
// org.employees (name, number, hire date of a user), auth.sessions (revoked
// on password change), auth.user_roles, auth.user_permissions.
package access

import (
	"fmt"
	"time"
)

// Permission is one row of the catalog, e.g. code "outlets.create".
type Permission struct {
	Code        string `json:"code"`
	Resource    string `json:"resource"`
	Action      string `json:"action"`
	Description string `json:"description"` // "" when not set
}

// Role is a role (Group) with what it grants.
type Role struct {
	ID          int64    `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	BuiltIn     bool     `json:"built_in"`    // super_admin: can't be changed or deleted
	UserCount   int      `json:"user_count"`  // users holding the role
	Permissions []string `json:"permissions"` // e.g. ["outlets.read"]
}

// UserSummary is a user as shown in the user list. A user can log in only
// when both the login and the employee record are active (IsActive).
type UserSummary struct {
	ID             int64    `json:"id"`
	Username       string   `json:"username"`
	FullName       string   `json:"full_name"`
	EmployeeNo     string   `json:"employee_no"`
	HireDate       string   `json:"hire_date"` // YYYY-MM-DD
	IsActive       bool     `json:"is_active"` // LoginActive && EmployeeActive
	LoginActive    bool     `json:"login_active"`
	EmployeeActive bool     `json:"employee_active"`
	Roles          []string `json:"roles"`
}

// NewUser is a login to create, together with its employee record.
type NewUser struct {
	Username     string
	PasswordHash string
	FullName     string
	EmployeeNo   string
	HireDate     time.Time
	Roles        []string // role codes
}

// UserUpdate is the editable account data of a user.
type UserUpdate struct {
	Username    string
	FullName    string // stored on the employee record
	LoginActive bool
}

// Override is a per-user allow or deny for one permission.
type Override struct {
	Permission string `json:"permission"` // e.g. "outlets.create"
	Effect     string `json:"effect"`     // "allow" or "deny"
}

const (
	EffectAllow = "allow"
	EffectDeny  = "deny"
)

// UserAccess is everything that decides what one user may do.
type UserAccess struct {
	UserSummary
	IsSuperAdmin bool       `json:"is_super_admin"` // may do everything, whatever Permissions says
	Overrides    []Override `json:"overrides"`
	Permissions  []string   `json:"permissions"` // effective: roles combined, then overrides
}

// Kind says which HTTP status an Error becomes.
type Kind int

const (
	KindInvalid  Kind = iota + 1 // 400
	KindNotFound                 // 404
	KindConflict                 // 409
)

// Error is a problem the client can fix. Its message is shown to the client.
type Error struct {
	Kind    Kind
	Message string
}

func (e *Error) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &Error{Kind: KindInvalid, Message: fmt.Sprintf(format, args...)}
}

func notFound(what string) error {
	return &Error{Kind: KindNotFound, Message: what + " not found"}
}

func conflict(format string, args ...any) error {
	return &Error{Kind: KindConflict, Message: fmt.Sprintf(format, args...)}
}
