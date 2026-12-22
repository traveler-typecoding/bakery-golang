package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a looked-up row does not exist.
var ErrNotFound = errors.New("not found")

// Repository holds the SQL for the auth schema.
type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) FindUserByUsername(ctx context.Context, username string) (User, error) {
	row := r.db.QueryRow(ctx, `
		SELECT u.id, u.employee_id, u.username, u.password_hash, e.full_name, u.is_active, e.is_active
		FROM auth.users u
		JOIN org.employees e ON e.id = u.employee_id
		WHERE u.username = $1`, username)
	return scanUser(row)
}

func (r *Repository) FindUserByID(ctx context.Context, id int64) (User, error) {
	row := r.db.QueryRow(ctx, `
		SELECT u.id, u.employee_id, u.username, u.password_hash, e.full_name, u.is_active, e.is_active
		FROM auth.users u
		JOIN org.employees e ON e.id = u.employee_id
		WHERE u.id = $1`, id)
	return scanUser(row)
}

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.EmployeeID, &u.Username, &u.PasswordHash, &u.FullName, &u.IsActive, &u.EmployeeActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("find user: %w", err)
	}
	return u, nil
}

// RoleCodes returns the user's role codes, e.g. ["cashier", "manager"].
func (r *Repository) RoleCodes(ctx context.Context, userID int64) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT r.code
		FROM auth.user_roles ur
		JOIN auth.roles r ON r.id = ur.role_id
		WHERE ur.user_id = $1
		ORDER BY r.code`, userID)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	if codes == nil {
		codes = []string{} // JSON [] instead of null
	}
	return codes, nil
}

// PermissionCodes returns the user's effective permissions, e.g.
// ["outlets.create", "outlets.read"]. A row in auth.user_permissions decides
// for its permission (allow or deny); otherwise a permission is allowed if any
// of the user's roles has it in auth.role_permissions.
func (r *Repository) PermissionCodes(ctx context.Context, userID int64) ([]string, error) {
	rows, err := r.db.Query(ctx, `
		SELECT p.resource || '.' || p.action
		FROM auth.permissions p
		LEFT JOIN auth.user_permissions up
		       ON up.permission_id = p.id AND up.user_id = $1
		WHERE up.effect = 'allow'
		   OR (up.effect IS NULL AND EXISTS (
		        SELECT 1
		        FROM auth.role_permissions rp
		        JOIN auth.user_roles ur ON ur.role_id = rp.role_id
		        WHERE ur.user_id = $1 AND rp.permission_id = p.id))
		ORDER BY p.resource, p.action`, userID)
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	codes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	if codes == nil {
		codes = []string{} // JSON [] instead of null
	}
	return codes, nil
}

func (r *Repository) UpdateLastLogin(ctx context.Context, userID int64) error {
	_, err := r.db.Exec(ctx, `UPDATE auth.users SET last_login_at = now() WHERE id = $1`, userID)
	if err != nil {
		return fmt.Errorf("update last login: %w", err)
	}
	return nil
}

func (r *Repository) CreateSession(ctx context.Context, s NewSession) (int64, error) {
	var id int64
	// Empty user agent / IP are stored as NULL.
	err := r.db.QueryRow(ctx, `
		INSERT INTO auth.sessions (user_id, token_hash, user_agent, ip_address, expires_at)
		VALUES ($1, $2, NULLIF($3::text, ''), NULLIF($4::text, '')::inet, $5)
		RETURNING id`,
		s.UserID, s.TokenHash, s.UserAgent, s.IP, s.ExpiresAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create session: %w", err)
	}
	return id, nil
}

func (r *Repository) FindSessionByTokenHash(ctx context.Context, tokenHash string) (Session, error) {
	var s Session
	err := r.db.QueryRow(ctx, `
		SELECT id, user_id, expires_at, revoked_at
		FROM auth.sessions
		WHERE token_hash = $1`, tokenHash,
	).Scan(&s.ID, &s.UserID, &s.ExpiresAt, &s.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("find session: %w", err)
	}
	return s, nil
}

// RevokeSession marks the session as logged out. Revoking twice is a no-op.
func (r *Repository) RevokeSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE auth.sessions SET revoked_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL`, tokenHash)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}
