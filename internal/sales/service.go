package sales

import (
	"context"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxNameLen   = 100
	maxEmailLen  = 254
	maxNotesLen  = 1000
	maxSearchLen = 100

	defaultListLimit = 50
	maxListLimit     = 200
)

// customerPhone is how a customer's phone is stored: 6 to 15 digits (the
// E.164 maximum) with an optional leading "+". Spaces, dashes, dots and
// brackets are removed first, so "0812-3456-7890" and "0812 3456 7890" are
// the same number and the unique index can catch a second customer with it.
var customerPhone = regexp.MustCompile(`^\+?[0-9]{6,15}$`)

// phoneSearch is a search that looks like (part of) a phone number: digits
// with an optional leading "+" and the usual separators.
var phoneSearch = regexp.MustCompile(`^\+?[0-9 ().-]*[0-9][0-9 ().-]*$`)

// phoneSeparators are the characters people type between digit groups.
var phoneSeparators = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "")

// oldestBirthDate is the earliest birth date accepted, to catch typos like 0198.
var oldestBirthDate = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// store is what the service needs from the database (*Repository).
type store interface {
	ListCustomers(ctx context.Context, q CustomerQuery) ([]Customer, error)
	GetCustomer(ctx context.Context, id int64) (Customer, error)
	CreateCustomer(ctx context.Context, in CustomerInput) (int64, error)
	UpdateCustomer(ctx context.Context, id int64, in CustomerInput) error
	DeleteCustomer(ctx context.Context, id int64) error
}

// Service holds the rules for customers. It knows nothing about HTTP; the
// routes have already checked the caller's permission.
type Service struct {
	store store
	now   func() time.Time
}

func NewService(repo *Repository) *Service {
	return &Service{store: repo, now: time.Now}
}

// ListCustomers returns up to limit customers matching search, by name, and
// whether there are more. limit 0 means the default (50); at most 200.
func (s *Service) ListCustomers(ctx context.Context, search string, limit int) ([]Customer, bool, error) {
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > maxSearchLen {
		return nil, false, invalid("search must be at most %d characters", maxSearchLen)
	}
	if limit == 0 {
		limit = defaultListLimit
	}
	if limit < 1 || limit > maxListLimit {
		return nil, false, invalid("limit must be 1 to %d", maxListLimit)
	}
	// Only a search that looks like a phone number is matched against phones,
	// so "Budi 2" doesn't find every phone with a 2 in it.
	phoneDigits := ""
	if phoneSearch.MatchString(search) {
		phoneDigits = digits(search)
	}
	// Ask for one more than shown, to know whether there are more.
	list, err := s.store.ListCustomers(ctx, CustomerQuery{
		Search:      search,
		PhoneDigits: phoneDigits,
		Limit:       limit + 1,
	})
	if err != nil {
		return nil, false, err
	}
	if len(list) > limit {
		return list[:limit], true, nil
	}
	return list, false, nil
}

func (s *Service) GetCustomer(ctx context.Context, id int64) (Customer, error) {
	return s.store.GetCustomer(ctx, id)
}

// CreateCustomer adds a customer with 0 loyalty points.
func (s *Service) CreateCustomer(ctx context.Context, in CustomerInput) (Customer, error) {
	in, err := s.cleanCustomer(in)
	if err != nil {
		return Customer{}, err
	}
	id, err := s.store.CreateCustomer(ctx, in)
	if err != nil {
		return Customer{}, err
	}
	return s.store.GetCustomer(ctx, id)
}

// UpdateCustomer replaces the customer's editable fields. Loyalty points are
// not editable here.
func (s *Service) UpdateCustomer(ctx context.Context, id int64, in CustomerInput) (Customer, error) {
	in, err := s.cleanCustomer(in)
	if err != nil {
		return Customer{}, err
	}
	if err := s.store.UpdateCustomer(ctx, id, in); err != nil {
		return Customer{}, err
	}
	return s.store.GetCustomer(ctx, id)
}

// DeleteCustomer deletes a customer no sale refers to.
func (s *Service) DeleteCustomer(ctx context.Context, id int64) error {
	return s.store.DeleteCustomer(ctx, id)
}

func (s *Service) cleanCustomer(in CustomerInput) (CustomerInput, error) {
	var err error
	if in.Name, err = cleanText("name", in.Name, maxNameLen); err != nil {
		return in, err
	}
	in.Phone = phoneSeparators.Replace(strings.TrimSpace(in.Phone))
	if in.Phone != "" && !customerPhone.MatchString(in.Phone) {
		return in, invalid("phone must be 6 to 15 digits, optionally starting with +")
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email != "" {
		addr, err := mail.ParseAddress(in.Email)
		if err != nil || addr.Name != "" || addr.Address != in.Email || len(in.Email) > maxEmailLen {
			return in, invalid("email must be a valid address like name@example.com")
		}
	}
	in.BirthDate = strings.TrimSpace(in.BirthDate)
	if in.BirthDate != "" {
		born, err := time.Parse(time.DateOnly, in.BirthDate)
		if err != nil {
			return in, invalid("birth_date must be YYYY-MM-DD")
		}
		now := s.now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		if born.Before(oldestBirthDate) || born.After(today) {
			return in, invalid("birth_date must be between 1900-01-01 and today")
		}
	}
	in.Notes = strings.TrimSpace(in.Notes)
	if utf8.RuneCountInString(in.Notes) > maxNotesLen {
		return in, invalid("notes must be at most %d characters", maxNotesLen)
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

// digits keeps only the ASCII digits of s: "+62 812" -> "62812".
func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
