// Package access is the super admin API for roles, the permissions each
// role grants, user accounts (create, edit,
// password), which roles each user holds, and per-user allow/deny
// overrides. Every route requires the super_admin role.
// Changes reach a user's access token at their next refresh (at most 15 min).
//
// Tables: auth.roles, auth.permissions, auth.role_permissions, auth.users,
// org.employees (name, number, hire date of a user), org.employee_assignments
// (the user's outlets and positions over time),
// auth.sessions (revoked on password change), auth.user_roles,
// auth.user_permissions.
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

// Role is a role with what it grants.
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
	// First job, from the hire date: both set, or both 0 for none.
	OutletID   int64
	PositionID int64
}

// Assignment is a position the employee holds at an outlet
// (org.employee_assignments), current or starting later.
type Assignment struct {
	ID           int64   `json:"id"`
	OutletID     int64   `json:"outlet_id"`
	OutletCode   string  `json:"outlet_code"`
	OutletName   string  `json:"outlet_name"`
	PositionID   int64   `json:"position_id"`
	PositionCode string  `json:"position_code"`
	PositionName string  `json:"position_name"`
	IsPrimary    bool    `json:"is_primary"`
	ValidFrom    string  `json:"valid_from"`    // YYYY-MM-DD, first day of the job
	ValidTo      *string `json:"valid_to"`      // YYYY-MM-DD, first day without it; null = open-ended
	ChangeReason string  `json:"change_reason"` // one of ChangeReasons
	Note         string  `json:"note"`          // "" when not set
}

// ChangeReasons are the values allowed in org.employee_assignments.change_reason.
var ChangeReasons = []string{"hire", "promotion", "demotion", "transfer", "position_change", "additional", "other"}

// NewAssignment is a job to give an existing employee.
type NewAssignment struct {
	OutletID     int64
	PositionID   int64
	ValidFrom    time.Time
	IsPrimary    bool // ends the current main job on ValidFrom
	ChangeReason string
	Note         string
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
	// Jobs held now or starting later, primary first.
	Assignments []Assignment `json:"assignments"`
	// Jobs that have ended (valid_to today or earlier), most recent first.
	JobHistory []Assignment `json:"job_history"`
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
