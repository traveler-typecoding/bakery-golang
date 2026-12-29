// Package org is the API for outlets (bakery stores) and positions (job
// titles). Each route needs its own permission, e.g. outlets.read or
// positions.update; super admins pass every check.
//
// Tables: org.outlets, org.positions. Employees are linked to them through
// org.employee_assignments (written by internal/access when a user is created).
package org

import (
	"fmt"
	"time"
)

// Outlet is one bakery store.
type Outlet struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"` // e.g. "JKT-01", stored in upper case
	Name      string    `json:"name"`
	Address   string    `json:"address"` // "" when not set
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OutletInput is the editable data of an outlet.
type OutletInput struct {
	Code     string
	Name     string
	Address  string
	IsActive bool
}

// Position is a job title, e.g. code "baker", name "Baker".
type Position struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

// PositionInput is the editable data of a position.
type PositionInput struct {
	Code     string
	Name     string
	IsActive bool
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
