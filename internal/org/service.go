package org

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLen    = 100
	maxAddressLen = 500
)

// outletCode: 2 to 20 upper-case letters, digits, dashes or underscores,
// starting with a letter or digit, e.g. "JKT-01". Input is upper-cased first,
// so "jkt-01" and "JKT-01" can't become two outlets.
var outletCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{1,19}$`)

// positionCode: like role codes, 2 to 50 lowercase letters, digits and
// underscores, starting with a letter, e.g. "baker", "store_manager".
var positionCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,49}$`)

// store is what the service needs from the database (*Repository).
type store interface {
	ListOutlets(ctx context.Context) ([]Outlet, error)
	GetOutlet(ctx context.Context, id int64) (Outlet, error)
	CreateOutlet(ctx context.Context, in OutletInput) (int64, error)
	UpdateOutlet(ctx context.Context, id int64, in OutletInput) error
	DeleteOutlet(ctx context.Context, id int64) error
	ListPositions(ctx context.Context) ([]Position, error)
	GetPosition(ctx context.Context, id int64) (Position, error)
	CreatePosition(ctx context.Context, in PositionInput) (int64, error)
	UpdatePosition(ctx context.Context, id int64, in PositionInput) error
	DeletePosition(ctx context.Context, id int64) error
}

// Service holds the rules for outlets and positions. It knows nothing about
// HTTP; the routes have already checked the caller's permission.
type Service struct {
	store store
}

func NewService(repo *Repository) *Service {
	return &Service{store: repo}
}

func (s *Service) ListOutlets(ctx context.Context) ([]Outlet, error) {
	return s.store.ListOutlets(ctx)
}

func (s *Service) GetOutlet(ctx context.Context, id int64) (Outlet, error) {
	return s.store.GetOutlet(ctx, id)
}

// CreateOutlet adds an active outlet.
func (s *Service) CreateOutlet(ctx context.Context, in OutletInput) (Outlet, error) {
	in.IsActive = true
	in, err := cleanOutlet(in)
	if err != nil {
		return Outlet{}, err
	}
	id, err := s.store.CreateOutlet(ctx, in)
	if err != nil {
		return Outlet{}, err
	}
	return s.store.GetOutlet(ctx, id)
}

// UpdateOutlet replaces the outlet's code, name, address and active flag.
// Other rows refer to the outlet by id, so changing the code is safe.
func (s *Service) UpdateOutlet(ctx context.Context, id int64, in OutletInput) (Outlet, error) {
	in, err := cleanOutlet(in)
	if err != nil {
		return Outlet{}, err
	}
	if err := s.store.UpdateOutlet(ctx, id, in); err != nil {
		return Outlet{}, err
	}
	return s.store.GetOutlet(ctx, id)
}

// DeleteOutlet deletes an outlet nothing refers to. One that employees,
// sales or stock rows use is a conflict: deactivate it instead.
func (s *Service) DeleteOutlet(ctx context.Context, id int64) error {
	return s.store.DeleteOutlet(ctx, id)
}

func (s *Service) ListPositions(ctx context.Context) ([]Position, error) {
	return s.store.ListPositions(ctx)
}

func (s *Service) GetPosition(ctx context.Context, id int64) (Position, error) {
	return s.store.GetPosition(ctx, id)
}

// CreatePosition adds an active position.
func (s *Service) CreatePosition(ctx context.Context, in PositionInput) (Position, error) {
	in.IsActive = true
	in, err := cleanPosition(in)
	if err != nil {
		return Position{}, err
	}
	id, err := s.store.CreatePosition(ctx, in)
	if err != nil {
		return Position{}, err
	}
	return s.store.GetPosition(ctx, id)
}

// UpdatePosition replaces the position's code, name and active flag.
func (s *Service) UpdatePosition(ctx context.Context, id int64, in PositionInput) (Position, error) {
	in, err := cleanPosition(in)
	if err != nil {
		return Position{}, err
	}
	if err := s.store.UpdatePosition(ctx, id, in); err != nil {
		return Position{}, err
	}
	return s.store.GetPosition(ctx, id)
}

// DeletePosition deletes a position no employee assignment refers to.
func (s *Service) DeletePosition(ctx context.Context, id int64) error {
	return s.store.DeletePosition(ctx, id)
}

func cleanOutlet(in OutletInput) (OutletInput, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if !outletCode.MatchString(in.Code) {
		return in, invalid("code must be 2 to 20 letters, digits, dashes or underscores, starting with a letter or digit")
	}
	var err error
	if in.Name, err = cleanText("name", in.Name, maxNameLen); err != nil {
		return in, err
	}
	in.Address = strings.TrimSpace(in.Address)
	if utf8.RuneCountInString(in.Address) > maxAddressLen {
		return in, invalid("address must be at most %d characters", maxAddressLen)
	}
	return in, nil
}

func cleanPosition(in PositionInput) (PositionInput, error) {
	in.Code = strings.TrimSpace(in.Code)
	if !positionCode.MatchString(in.Code) {
		return in, invalid("code must be 2 to 50 lowercase letters, digits or underscores, starting with a letter")
	}
	var err error
	if in.Name, err = cleanText("name", in.Name, maxNameLen); err != nil {
		return in, err
	}
	return in, nil
}

// cleanText trims a required text field and checks its length.
func cleanText(field, value string, maxLen int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalid("%s is required", field)
	}
	if utf8.RuneCountInString(value) > maxLen {
		return "", invalid("%s must be at most %d characters", field, maxLen)
	}
	return value, nil
}
