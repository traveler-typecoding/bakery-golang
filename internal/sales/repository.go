package sales

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository holds the SQL for sales.customers.
type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Empty optional fields are stored as NULL and read back as "".
const selectCustomers = `
	SELECT id, name, COALESCE(phone, ''), COALESCE(email, ''),
	       COALESCE(to_char(birth_date, 'YYYY-MM-DD'), ''), loyalty_points,
	       COALESCE(notes, ''), created_at, updated_at
	FROM sales.customers`

func customerFields(c *Customer) []any {
	return []any{&c.ID, &c.Name, &c.Phone, &c.Email, &c.BirthDate, &c.LoyaltyPoints,
		&c.Notes, &c.CreatedAt, &c.UpdatedAt}
}

// likeEscaper makes % and _ in a search match themselves (\ is LIKE's
// default escape character).
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListCustomers returns up to q.Limit customers by name. With a search, a
// customer matches when the name or email contains it (any case) or the
// phone contains its digits.
func (r *Repository) ListCustomers(ctx context.Context, q CustomerQuery) ([]Customer, error) {
	pattern, phonePattern := "", ""
	if q.Search != "" {
		pattern = "%" + likeEscaper.Replace(q.Search) + "%"
	}
	if q.PhoneDigits != "" {
		phonePattern = "%" + q.PhoneDigits + "%"
	}
	rows, err := r.db.Query(ctx, selectCustomers+`
		WHERE $1::text = ''
		   OR name ILIKE $1 OR email ILIKE $1
		   OR ($2::text <> '' AND phone LIKE $2)
		ORDER BY name, id
		LIMIT $3`, pattern, phonePattern, q.Limit)
	if err != nil {
		return nil, fmt.Errorf("list customers: %w", err)
	}
	list := []Customer{}
	var c Customer
	if _, err := pgx.ForEachRow(rows, customerFields(&c), func() error {
		list = append(list, c)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("list customers: %w", err)
	}
	return list, nil
}

func (r *Repository) GetCustomer(ctx context.Context, id int64) (Customer, error) {
	var c Customer
	err := r.db.QueryRow(ctx, selectCustomers+` WHERE id = $1`, id).Scan(customerFields(&c)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, notFound("customer")
	}
	if err != nil {
		return Customer{}, fmt.Errorf("get customer: %w", err)
	}
	return c, nil
}

func (r *Repository) CreateCustomer(ctx context.Context, in CustomerInput) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO sales.customers (name, phone, email, birth_date, notes)
		VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), NULLIF($4, '')::date, NULLIF($5, ''))
		RETURNING id`,
		in.Name, in.Phone, in.Email, in.BirthDate, in.Notes,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, phoneTaken(in.Phone)
	}
	if err != nil {
		return 0, fmt.Errorf("create customer: %w", err)
	}
	return id, nil
}

func (r *Repository) UpdateCustomer(ctx context.Context, id int64, in CustomerInput) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE sales.customers
		SET name = $2, phone = NULLIF($3, ''), email = NULLIF($4, ''),
		    birth_date = NULLIF($5, '')::date, notes = NULLIF($6, ''), updated_at = now()
		WHERE id = $1`, id, in.Name, in.Phone, in.Email, in.BirthDate, in.Notes)
	if isUniqueViolation(err) {
		return phoneTaken(in.Phone)
	}
	if err != nil {
		return fmt.Errorf("update customer: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("customer")
	}
	return nil
}

// DeleteCustomer fails with a conflict while a sale refers to the customer;
// the foreign key has no ON DELETE CASCADE, so PostgreSQL refuses the delete.
func (r *Repository) DeleteCustomer(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM sales.customers WHERE id = $1`, id)
	if isForeignKeyViolation(err) {
		return conflict("the customer has sales, so it can't be deleted")
	}
	if err != nil {
		return fmt.Errorf("delete customer: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("customer")
	}
	return nil
}

// phone is the only unique column of sales.customers.
func phoneTaken(phone string) error {
	return conflict("another customer already has phone %s", phone)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
