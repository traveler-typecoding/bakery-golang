// Package auth handles login, token refresh, logout, the JWT middleware and
// permission checks.
// Tables: auth.users, auth.user_roles, auth.roles, auth.sessions,
// auth.permissions, auth.role_permissions, auth.user_permissions.
package auth

import "time"

// User is a login joined with its employee record.
type User struct {
	ID             int64
	EmployeeID     int64
	Username       string
	PasswordHash   string
	FullName       string
	IsActive       bool // auth.users.is_active
	EmployeeActive bool // org.employees.is_active
}

// CanLogIn reports whether both the login and the employee are active.
func (u User) CanLogIn() bool {
	return u.IsActive && u.EmployeeActive
}

// Session is one login on one device, identified by its refresh token.
type Session struct {
	ID        int64
	UserID    int64
	ExpiresAt time.Time
	RevokedAt *time.Time
}

// ValidAt reports whether the session can still issue access tokens at t.
func (s Session) ValidAt(t time.Time) bool {
	return s.RevokedAt == nil && t.Before(s.ExpiresAt)
}

// NewSession holds the values for inserting a session row.
type NewSession struct {
	UserID    int64
	TokenHash string
	UserAgent string
	IP        string
	ExpiresAt time.Time
}

// UserInfo is the user as returned by the API. Permissions are the effective
// ones, e.g. "outlets.create"; a super_admin may do everything even if the
// list is empty.
type UserInfo struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	FullName    string   `json:"full_name"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions"`
}
