// Package sales is the API for the sales area. For now it holds customers
// (sales.customers); sales, payments and refunds come later. Each route needs
// its own permission, e.g. customers.read; super admins pass every check.
package sales

import (
	"fmt"
	"time"
)

// Customer is a person the bakery sells to and wants to remember, e.g. for
// loyalty points. Walk-in sales have no customer.
type Customer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"` // "" when not set; digits with an optional leading "+"
	Email string `json:"email"` // "" when not set
	// BirthDate is YYYY-MM-DD, "" when not set.
	BirthDate string `json:"birth_date"`
	// LoyaltyPoints is read-only here: sales will change it later.
	LoyaltyPoints int       `json:"loyalty_points"`
	Notes         string    `json:"notes"` // "" when not set
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// CustomerInput is the editable data of a customer.
type CustomerInput struct {
	Name      string
	Phone     string
	Email     string
	BirthDate string // YYYY-MM-DD or ""
	Notes     string
}

// CustomerQuery filters the customer list.
type CustomerQuery struct {
	// Search matches part of the name or email (any case), or part of the
	// phone number (see PhoneDigits). Empty lists everyone.
	Search string
	// PhoneDigits are the digits of Search when it looks like a phone number
	// ("0812 34" -> "081234"), else "". Only then are phones matched.
	PhoneDigits string
	Limit       int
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
