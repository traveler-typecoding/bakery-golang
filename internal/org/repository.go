package org

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository holds the SQL for org.outlets and org.positions.
type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// An empty address is stored as NULL and read back as "".
const selectOutlets = `
	SELECT id, code, name, COALESCE(address, ''), is_active, created_at, updated_at
	FROM org.outlets`

func outletFields(o *Outlet) []any {
	return []any{&o.ID, &o.Code, &o.Name, &o.Address, &o.IsActive, &o.CreatedAt, &o.UpdatedAt}
}

// ListOutlets returns every outlet, active and inactive, by name.
func (r *Repository) ListOutlets(ctx context.Context) ([]Outlet, error) {
	rows, err := r.db.Query(ctx, selectOutlets+` ORDER BY name, code`)
	if err != nil {
		return nil, fmt.Errorf("list outlets: %w", err)
	}
	list := []Outlet{}
	var o Outlet
	if _, err := pgx.ForEachRow(rows, outletFields(&o), func() error {
		list = append(list, o)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("list outlets: %w", err)
	}
	return list, nil
}

func (r *Repository) GetOutlet(ctx context.Context, id int64) (Outlet, error) {
	var o Outlet
	err := r.db.QueryRow(ctx, selectOutlets+` WHERE id = $1`, id).Scan(outletFields(&o)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Outlet{}, notFound("outlet")
	}
	if err != nil {
		return Outlet{}, fmt.Errorf("get outlet: %w", err)
	}
	return o, nil
}

func (r *Repository) CreateOutlet(ctx context.Context, in OutletInput) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO org.outlets (code, name, address, is_active)
		VALUES ($1, $2, NULLIF($3, ''), $4) RETURNING id`,
		in.Code, in.Name, in.Address, in.IsActive,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, conflict("an outlet with code %q already exists", in.Code)
	}
	if err != nil {
		return 0, fmt.Errorf("create outlet: %w", err)
	}
	return id, nil
}

func (r *Repository) UpdateOutlet(ctx context.Context, id int64, in OutletInput) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE org.outlets
		SET code = $2, name = $3, address = NULLIF($4, ''), is_active = $5, updated_at = now()
		WHERE id = $1`, id, in.Code, in.Name, in.Address, in.IsActive)
	if isUniqueViolation(err) {
		return conflict("an outlet with code %q already exists", in.Code)
	}
	if err != nil {
		return fmt.Errorf("update outlet: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("outlet")
	}
	return nil
}

// DeleteOutlet fails with a conflict while any row (an employee assignment,
// a sale, a stock movement, ...) refers to the outlet; the foreign keys
// have no ON DELETE CASCADE, so PostgreSQL refuses the delete.
func (r *Repository) DeleteOutlet(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM org.outlets WHERE id = $1`, id)
	if isForeignKeyViolation(err) {
		return conflict("the outlet is still used by employees or other records; make it inactive instead")
	}
	if err != nil {
		return fmt.Errorf("delete outlet: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("outlet")
	}
	return nil
}

const selectPositions = `SELECT id, code, name, is_active FROM org.positions`

func positionFields(p *Position) []any {
	return []any{&p.ID, &p.Code, &p.Name, &p.IsActive}
}

// ListPositions returns every position, active and inactive, by name.
func (r *Repository) ListPositions(ctx context.Context) ([]Position, error) {
	rows, err := r.db.Query(ctx, selectPositions+` ORDER BY name, code`)
	if err != nil {
		return nil, fmt.Errorf("list positions: %w", err)
	}
	list := []Position{}
	var p Position
	if _, err := pgx.ForEachRow(rows, positionFields(&p), func() error {
		list = append(list, p)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("list positions: %w", err)
	}
	return list, nil
}

func (r *Repository) GetPosition(ctx context.Context, id int64) (Position, error) {
	var p Position
	err := r.db.QueryRow(ctx, selectPositions+` WHERE id = $1`, id).Scan(positionFields(&p)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Position{}, notFound("position")
	}
	if err != nil {
		return Position{}, fmt.Errorf("get position: %w", err)
	}
	return p, nil
}

func (r *Repository) CreatePosition(ctx context.Context, in PositionInput) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO org.positions (code, name, is_active)
		VALUES ($1, $2, $3) RETURNING id`, in.Code, in.Name, in.IsActive,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, conflict("a position with code %q already exists", in.Code)
	}
	if err != nil {
		return 0, fmt.Errorf("create position: %w", err)
	}
	return id, nil
}

func (r *Repository) UpdatePosition(ctx context.Context, id int64, in PositionInput) error {
	tag, err := r.db.Exec(ctx, `
		UPDATE org.positions SET code = $2, name = $3, is_active = $4
		WHERE id = $1`, id, in.Code, in.Name, in.IsActive)
	if isUniqueViolation(err) {
		return conflict("a position with code %q already exists", in.Code)
	}
	if err != nil {
		return fmt.Errorf("update position: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("position")
	}
	return nil
}

// DeletePosition fails with a conflict while an employee assignment (current
// or past) refers to the position.
func (r *Repository) DeletePosition(ctx context.Context, id int64) error {
	tag, err := r.db.Exec(ctx, `DELETE FROM org.positions WHERE id = $1`, id)
	if isForeignKeyViolation(err) {
		return conflict("the position is still used by employees; make it inactive instead")
	}
	if err != nil {
		return fmt.Errorf("delete position: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("position")
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
