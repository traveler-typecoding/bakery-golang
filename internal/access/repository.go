package access

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"bakery-golang/internal/auth"
)

// Repository holds the SQL for managing roles and permissions. Each Replace
// method runs in one transaction and locks the role or user row first, so two
// admins saving the same role or user at once are applied one after the other.
type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// ListPermissions returns the catalog, by resource, then create/read/update/delete.
func (r *Repository) ListPermissions(ctx context.Context) ([]Permission, error) {
	rows, err := r.db.Query(ctx, `
		SELECT resource || '.' || action, resource, action, COALESCE(description, '')
		FROM auth.permissions
		ORDER BY resource, array_position(ARRAY['create', 'read', 'update', 'delete'], action)`)
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	list := []Permission{}
	var p Permission
	_, err = pgx.ForEachRow(rows, []any{&p.Code, &p.Resource, &p.Action, &p.Description}, func() error {
		list = append(list, p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	return list, nil
}

const selectRoles = `
	SELECT r.id, r.code, r.name,
	       (SELECT count(*) FROM auth.user_roles ur WHERE ur.role_id = r.id),
	       ARRAY(SELECT p.resource || '.' || p.action
	             FROM auth.role_permissions rp
	             JOIN auth.permissions p ON p.id = rp.permission_id
	             WHERE rp.role_id = r.id
	             ORDER BY 1)
	FROM auth.roles r`

func (r *Repository) ListRoles(ctx context.Context) ([]Role, error) {
	rows, err := r.db.Query(ctx, selectRoles+` ORDER BY r.name`)
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	list := []Role{}
	var role Role
	_, err = pgx.ForEachRow(rows, []any{&role.ID, &role.Code, &role.Name, &role.UserCount, &role.Permissions}, func() error {
		role.BuiltIn = role.Code == auth.RoleSuperAdmin
		list = append(list, role)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}
	return list, nil
}

func (r *Repository) GetRole(ctx context.Context, id int64) (Role, error) {
	var role Role
	err := r.db.QueryRow(ctx, selectRoles+` WHERE r.id = $1`, id).
		Scan(&role.ID, &role.Code, &role.Name, &role.UserCount, &role.Permissions)
	if errors.Is(err, pgx.ErrNoRows) {
		return Role{}, notFound("role")
	}
	if err != nil {
		return Role{}, fmt.Errorf("get role: %w", err)
	}
	role.BuiltIn = role.Code == auth.RoleSuperAdmin
	return role, nil
}

func (r *Repository) CreateRole(ctx context.Context, code, name string) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx,
		`INSERT INTO auth.roles (code, name) VALUES ($1, $2) RETURNING id`, code, name,
	).Scan(&id)
	if isUniqueViolation(err) {
		return 0, conflict("a role with code %q already exists", code)
	}
	if err != nil {
		return 0, fmt.Errorf("create role: %w", err)
	}
	return id, nil
}

func (r *Repository) RenameRole(ctx context.Context, id int64, name string) error {
	tag, err := r.db.Exec(ctx, `UPDATE auth.roles SET name = $2 WHERE id = $1`, id, name)
	if err != nil {
		return fmt.Errorf("rename role: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return notFound("role")
	}
	return nil
}

// ReplaceRolePermissions makes the role grant exactly the given permission
// codes. Rows that stay keep their original granted_by and granted_at.
func (r *Repository) ReplaceRolePermissions(ctx context.Context, roleID int64, codes []string, grantedBy int64) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockRow(ctx, tx, `SELECT 1 FROM auth.roles WHERE id = $1 FOR UPDATE`, roleID, "role"); err != nil {
			return err
		}
		ids, err := permissionIDs(ctx, tx, codes)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth.role_permissions
			WHERE role_id = $1 AND permission_id <> ALL($2)`, roleID, ids); err != nil {
			return fmt.Errorf("remove role permissions: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.role_permissions (role_id, permission_id, granted_by)
			SELECT $1, unnest($2::bigint[]), $3
			ON CONFLICT DO NOTHING`, roleID, ids, grantedBy); err != nil {
			return fmt.Errorf("add role permissions: %w", err)
		}
		return nil
	})
}

// DeleteRole deletes a role that no user holds, together with its
// permission rows. It fails with a conflict while users still hold it.
func (r *Repository) DeleteRole(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// FOR UPDATE makes a concurrent ReplaceUserRoles (FOR KEY SHARE on
		// the role) wait, so no one is given the role while it is deleted.
		if err := lockRow(ctx, tx, `SELECT 1 FROM auth.roles WHERE id = $1 FOR UPDATE`, id, "role"); err != nil {
			return err
		}
		var users int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM auth.user_roles WHERE role_id = $1`, id).Scan(&users); err != nil {
			return fmt.Errorf("count role users: %w", err)
		}
		if users > 0 {
			return conflict("the role is still given to %d user(s); remove it from them first", users)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth.role_permissions WHERE role_id = $1`, id); err != nil {
			return fmt.Errorf("delete role permissions: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM auth.roles WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete role: %w", err)
		}
		return nil
	})
}

const selectUsers = `
	SELECT u.id, u.username, e.full_name, e.employee_no, to_char(e.hire_date, 'YYYY-MM-DD'),
	       u.is_active, e.is_active,
	       ARRAY(SELECT r.code
	             FROM auth.user_roles ur
	             JOIN auth.roles r ON r.id = ur.role_id
	             WHERE ur.user_id = u.id
	             ORDER BY r.code)
	FROM auth.users u
	JOIN org.employees e ON e.id = u.employee_id`

func userFields(u *UserSummary) []any {
	return []any{&u.ID, &u.Username, &u.FullName, &u.EmployeeNo, &u.HireDate, &u.LoginActive, &u.EmployeeActive, &u.Roles}
}

func (r *Repository) ListUsers(ctx context.Context) ([]UserSummary, error) {
	rows, err := r.db.Query(ctx, selectUsers+` ORDER BY u.username`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	list := []UserSummary{}
	var u UserSummary
	_, err = pgx.ForEachRow(rows, userFields(&u), func() error {
		u.IsActive = u.LoginActive && u.EmployeeActive
		list = append(list, u)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	return list, nil
}

func (r *Repository) GetUser(ctx context.Context, id int64) (UserSummary, error) {
	var u UserSummary
	err := r.db.QueryRow(ctx, selectUsers+` WHERE u.id = $1`, id).Scan(userFields(&u)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserSummary{}, notFound("user")
	}
	if err != nil {
		return UserSummary{}, fmt.Errorf("get user: %w", err)
	}
	u.IsActive = u.LoginActive && u.EmployeeActive
	return u, nil
}

// CreateUser inserts the employee record, the login, its roles and, when
// given, the first job (primary assignment from the hire date) in one
// transaction and returns the new user id.
func (r *Repository) CreateUser(ctx context.Context, u NewUser, grantedBy int64) (int64, error) {
	var userID int64
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		// FOR KEY SHARE: a concurrent DeleteRole waits until this commits.
		rows, err := tx.Query(ctx, `SELECT code, id FROM auth.roles WHERE code = ANY($1) FOR KEY SHARE`, u.Roles)
		if err != nil {
			return fmt.Errorf("find roles: %w", err)
		}
		roleIDs, err := idsInOrder(rows, u.Roles, "roles")
		if err != nil {
			return err
		}

		var employeeID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO org.employees (employee_no, full_name, hire_date)
			VALUES ($1, $2, $3) RETURNING id`, u.EmployeeNo, u.FullName, u.HireDate,
		).Scan(&employeeID)
		if isUniqueViolation(err) {
			return conflict("employee number %q is already used", u.EmployeeNo)
		}
		if err != nil {
			return fmt.Errorf("create employee: %w", err)
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO auth.users (employee_id, username, password_hash)
			VALUES ($1, $2, $3) RETURNING id`, employeeID, u.Username, u.PasswordHash,
		).Scan(&userID)
		if isUniqueViolation(err) {
			return conflict("username %q is already taken", u.Username)
		}
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.user_roles (user_id, role_id, granted_by)
			SELECT $1, unnest($2::bigint[]), $3`, userID, roleIDs, grantedBy); err != nil {
			return fmt.Errorf("add user roles: %w", err)
		}

		if u.OutletID == 0 {
			return nil
		}
		// FOR KEY SHARE: a concurrent delete of the outlet or position waits.
		if err := lockActive(ctx, tx, `SELECT is_active FROM org.outlets WHERE id = $1 FOR KEY SHARE`, u.OutletID, "outlet"); err != nil {
			return err
		}
		if err := lockActive(ctx, tx, `SELECT is_active FROM org.positions WHERE id = $1 FOR KEY SHARE`, u.PositionID, "position"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO org.employee_assignments
			  (employee_id, outlet_id, position_id, is_primary, valid_from, change_reason, created_by)
			VALUES ($1, $2, $3, true, $4, 'hire', $5)`,
			employeeID, u.OutletID, u.PositionID, u.HireDate, grantedBy); err != nil {
			return fmt.Errorf("add employee assignment: %w", err)
		}
		return nil
	})
	return userID, err
}

// lockActive runs a "SELECT is_active ... FOR KEY SHARE" for an id from the
// request body. A missing or inactive row is an invalid-request error.
func lockActive(ctx context.Context, tx pgx.Tx, query string, id int64, what string) error {
	var active bool
	err := tx.QueryRow(ctx, query, id).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("unknown %s %d", what, id)
	}
	if err != nil {
		return fmt.Errorf("find %s: %w", what, err)
	}
	if !active {
		return invalid("the %s is inactive", what)
	}
	return nil
}

// lockEmployee locks the user's employee record, so changes to one
// employee's jobs run one after the other, and returns its id and hire date.
func lockEmployee(ctx context.Context, tx pgx.Tx, userID int64) (int64, time.Time, error) {
	var employeeID int64
	var hired time.Time
	err := tx.QueryRow(ctx, `
		SELECT e.id, e.hire_date
		FROM auth.users u
		JOIN org.employees e ON e.id = u.employee_id
		WHERE u.id = $1
		FOR UPDATE OF e`, userID).Scan(&employeeID, &hired)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, time.Time{}, notFound("user")
	}
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("lock employee: %w", err)
	}
	return employeeID, hired, nil
}

// AddAssignment gives the user's employee a job from a.ValidFrom. For a main
// job, every main job that still applies on that day is ended then (or
// removed, if it starts that same day, so it never applied). A main job that
// only starts later is a conflict.
func (r *Repository) AddAssignment(ctx context.Context, userID int64, a NewAssignment, createdBy int64) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		employeeID, hired, err := lockEmployee(ctx, tx, userID)
		if err != nil {
			return err
		}
		if a.ValidFrom.Before(hired) {
			return invalid("the start date can't be before the hire date (%s)", hired.Format(time.DateOnly))
		}
		// FOR KEY SHARE: a concurrent delete of the outlet or position waits.
		if err := lockActive(ctx, tx, `SELECT is_active FROM org.outlets WHERE id = $1 FOR KEY SHARE`, a.OutletID, "outlet"); err != nil {
			return err
		}
		if err := lockActive(ctx, tx, `SELECT is_active FROM org.positions WHERE id = $1 FOR KEY SHARE`, a.PositionID, "position"); err != nil {
			return err
		}

		if a.IsPrimary {
			type job struct {
				ID        int64
				ValidFrom time.Time
			}
			rows, err := tx.Query(ctx, `
				SELECT id, valid_from
				FROM org.employee_assignments
				WHERE employee_id = $1 AND is_primary
				  AND (valid_to IS NULL OR valid_to > $2)`, employeeID, a.ValidFrom)
			if err != nil {
				return fmt.Errorf("find main jobs: %w", err)
			}
			mains, err := pgx.CollectRows(rows, pgx.RowToStructByPos[job])
			if err != nil {
				return fmt.Errorf("find main jobs: %w", err)
			}
			for _, m := range mains {
				switch {
				case m.ValidFrom.After(a.ValidFrom):
					return conflict("a main job starting on %s is already planned; end it first", m.ValidFrom.Format(time.DateOnly))
				case m.ValidFrom.Equal(a.ValidFrom):
					_, err = tx.Exec(ctx, `DELETE FROM org.employee_assignments WHERE id = $1`, m.ID)
				default:
					_, err = tx.Exec(ctx, `UPDATE org.employee_assignments SET valid_to = $2 WHERE id = $1`, m.ID, a.ValidFrom)
				}
				if err != nil {
					return fmt.Errorf("end main job: %w", err)
				}
			}
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO org.employee_assignments
			  (employee_id, outlet_id, position_id, is_primary, valid_from, change_reason, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8)`,
			employeeID, a.OutletID, a.PositionID, a.IsPrimary, a.ValidFrom, a.ChangeReason, a.Note, createdBy)
		if isExclusionViolation(err) {
			return conflict("the employee already has this position at this outlet in that period")
		}
		if err != nil {
			return fmt.Errorf("add employee assignment: %w", err)
		}
		return nil
	})
}

// EndAssignment sets the job's end date (validTo, the first day without it).
// A job ended on its start date is removed instead. A job that has already
// ended can't be changed.
func (r *Repository) EndAssignment(ctx context.Context, userID, assignmentID int64, validTo time.Time) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		employeeID, _, err := lockEmployee(ctx, tx, userID)
		if err != nil {
			return err
		}
		var from time.Time
		var ended bool
		err = tx.QueryRow(ctx, `
			SELECT valid_from, valid_to IS NOT NULL AND valid_to <= CURRENT_DATE
			FROM org.employee_assignments
			WHERE id = $1 AND employee_id = $2`, assignmentID, employeeID).Scan(&from, &ended)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("job")
		}
		if err != nil {
			return fmt.Errorf("find job: %w", err)
		}
		switch {
		case ended:
			return conflict("the job has already ended")
		case validTo.Before(from):
			return invalid("the end date can't be before the start date (%s)", from.Format(time.DateOnly))
		case validTo.Equal(from):
			_, err = tx.Exec(ctx, `DELETE FROM org.employee_assignments WHERE id = $1`, assignmentID)
		default:
			_, err = tx.Exec(ctx, `UPDATE org.employee_assignments SET valid_to = $2 WHERE id = $1`, assignmentID, validTo)
		}
		if err != nil {
			return fmt.Errorf("end job: %w", err)
		}
		return nil
	})
}

// selectAssignments reads a user's jobs; add the period condition and order.
const selectAssignments = `
	SELECT a.id, o.id, o.code, o.name, p.id, p.code, p.name,
	       a.is_primary, to_char(a.valid_from, 'YYYY-MM-DD'), to_char(a.valid_to, 'YYYY-MM-DD'),
	       a.change_reason, COALESCE(a.note, '')
	FROM auth.users u
	JOIN org.employee_assignments a ON a.employee_id = u.employee_id
	JOIN org.outlets o ON o.id = a.outlet_id
	JOIN org.positions p ON p.id = a.position_id
	WHERE u.id = $1`

// ListAssignments returns the user's jobs that haven't ended (current or
// starting later), primary first.
func (r *Repository) ListAssignments(ctx context.Context, userID int64) ([]Assignment, error) {
	return r.listAssignments(ctx, selectAssignments+`
		  AND (a.valid_to IS NULL OR a.valid_to > CURRENT_DATE)
		ORDER BY a.is_primary DESC, a.valid_from, o.name, p.name`, userID)
}

// ListJobHistory returns the user's jobs that have ended (valid_to today or
// earlier), the most recently ended first.
func (r *Repository) ListJobHistory(ctx context.Context, userID int64) ([]Assignment, error) {
	return r.listAssignments(ctx, selectAssignments+`
		  AND a.valid_to <= CURRENT_DATE
		ORDER BY a.valid_to DESC, a.valid_from DESC, a.id DESC`, userID)
}

func (r *Repository) listAssignments(ctx context.Context, query string, userID int64) ([]Assignment, error) {
	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list assignments: %w", err)
	}
	list := []Assignment{}
	var a Assignment
	_, err = pgx.ForEachRow(rows, []any{
		&a.ID, &a.OutletID, &a.OutletCode, &a.OutletName, &a.PositionID, &a.PositionCode, &a.PositionName,
		&a.IsPrimary, &a.ValidFrom, &a.ValidTo, &a.ChangeReason, &a.Note,
	}, func() error {
		list = append(list, a)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list assignments: %w", err)
	}
	return list, nil
}

// UpdateUser changes the username and login status (auth.users) and the
// full name (org.employees).
func (r *Repository) UpdateUser(ctx context.Context, id int64, u UserUpdate) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var employeeID int64
		err := tx.QueryRow(ctx, `SELECT employee_id FROM auth.users WHERE id = $1 FOR UPDATE`, id).Scan(&employeeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound("user")
		}
		if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		_, err = tx.Exec(ctx, `UPDATE auth.users SET username = $2, is_active = $3 WHERE id = $1`,
			id, u.Username, u.LoginActive)
		if isUniqueViolation(err) {
			return conflict("username %q is already taken", u.Username)
		}
		if err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE org.employees SET full_name = $2, updated_at = now()
			WHERE id = $1 AND full_name IS DISTINCT FROM $2`, employeeID, u.FullName); err != nil {
			return fmt.Errorf("update employee: %w", err)
		}
		return nil
	})
}

// SetPassword stores a new password hash and logs the user out everywhere
// (revokes their sessions), so the old password's sessions can't refresh.
func (r *Repository) SetPassword(ctx context.Context, id int64, passwordHash string) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE auth.users SET password_hash = $2 WHERE id = $1`, id, passwordHash)
		if err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return notFound("user")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE auth.sessions SET revoked_at = now()
			WHERE user_id = $1 AND revoked_at IS NULL`, id); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		return nil
	})
}

func (r *Repository) ListOverrides(ctx context.Context, userID int64) ([]Override, error) {
	rows, err := r.db.Query(ctx, `
		SELECT p.resource || '.' || p.action, up.effect
		FROM auth.user_permissions up
		JOIN auth.permissions p ON p.id = up.permission_id
		WHERE up.user_id = $1
		ORDER BY 1`, userID)
	if err != nil {
		return nil, fmt.Errorf("list overrides: %w", err)
	}
	list := []Override{}
	var o Override
	_, err = pgx.ForEachRow(rows, []any{&o.Permission, &o.Effect}, func() error {
		list = append(list, o)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list overrides: %w", err)
	}
	return list, nil
}

// ReplaceUserRoles makes the user hold exactly the given roles, except
// super_admin: a user who has it keeps it, because only cmd/seed manages it.
func (r *Repository) ReplaceUserRoles(ctx context.Context, userID int64, codes []string, grantedBy int64) error {
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockRow(ctx, tx, `SELECT 1 FROM auth.users WHERE id = $1 FOR UPDATE`, userID, "user"); err != nil {
			return err
		}
		// FOR KEY SHARE: a concurrent DeleteRole waits until this commits.
		rows, err := tx.Query(ctx, `SELECT code, id FROM auth.roles WHERE code = ANY($1) FOR KEY SHARE`, codes)
		if err != nil {
			return fmt.Errorf("find roles: %w", err)
		}
		ids, err := idsInOrder(rows, codes, "roles")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth.user_roles ur
			USING auth.roles r
			WHERE r.id = ur.role_id
			  AND ur.user_id = $1
			  AND ur.role_id <> ALL($2)
			  AND r.code <> $3`, userID, ids, auth.RoleSuperAdmin); err != nil {
			return fmt.Errorf("remove user roles: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.user_roles (user_id, role_id, granted_by)
			SELECT $1, unnest($2::bigint[]), $3
			ON CONFLICT DO NOTHING`, userID, ids, grantedBy); err != nil {
			return fmt.Errorf("add user roles: %w", err)
		}
		return nil
	})
}

// ReplaceUserOverrides makes the user's overrides exactly the given list.
// Rows whose effect doesn't change keep their granted_by and granted_at.
func (r *Repository) ReplaceUserOverrides(ctx context.Context, userID int64, overrides []Override, grantedBy int64) error {
	codes := make([]string, len(overrides))
	effects := make([]string, len(overrides))
	for i, o := range overrides {
		codes[i], effects[i] = o.Permission, o.Effect
	}
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := lockRow(ctx, tx, `SELECT 1 FROM auth.users WHERE id = $1 FOR UPDATE`, userID, "user"); err != nil {
			return err
		}
		ids, err := permissionIDs(ctx, tx, codes)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth.user_permissions
			WHERE user_id = $1 AND permission_id <> ALL($2)`, userID, ids); err != nil {
			return fmt.Errorf("remove overrides: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth.user_permissions (user_id, permission_id, effect, granted_by)
			SELECT $1, t.permission_id, t.effect, $4
			FROM unnest($2::bigint[], $3::text[]) AS t(permission_id, effect)
			ON CONFLICT (user_id, permission_id) DO UPDATE
			   SET effect = EXCLUDED.effect, granted_by = EXCLUDED.granted_by, granted_at = now()
			 WHERE auth.user_permissions.effect <> EXCLUDED.effect`,
			userID, ids, effects, grantedBy); err != nil {
			return fmt.Errorf("save overrides: %w", err)
		}
		return nil
	})
}

// lockRow runs a "SELECT 1 ... FOR UPDATE" and turns no row into notFound(what).
func lockRow(ctx context.Context, tx pgx.Tx, query string, id int64, what string) error {
	var one int
	err := tx.QueryRow(ctx, query, id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(what)
	}
	if err != nil {
		return fmt.Errorf("lock %s: %w", what, err)
	}
	return nil
}

// permissionIDs maps permission codes to ids, in the same order. Unknown
// codes are an invalid-request error.
func permissionIDs(ctx context.Context, tx pgx.Tx, codes []string) ([]int64, error) {
	rows, err := tx.Query(ctx, `
		SELECT resource || '.' || action, id
		FROM auth.permissions
		WHERE resource || '.' || action = ANY($1)`, codes)
	if err != nil {
		return nil, fmt.Errorf("find permissions: %w", err)
	}
	return idsInOrder(rows, codes, "permissions")
}

// idsInOrder reads (code, id) rows and returns the ids in the order of codes.
// The result is never nil, so "<> ALL($n)" with no codes matches every row.
func idsInOrder(rows pgx.Rows, codes []string, what string) ([]int64, error) {
	found := make(map[string]int64, len(codes))
	var code string
	var id int64
	if _, err := pgx.ForEachRow(rows, []any{&code, &id}, func() error {
		found[code] = id
		return nil
	}); err != nil {
		return nil, fmt.Errorf("find %s: %w", what, err)
	}
	ids := make([]int64, 0, len(codes))
	var unknown []string
	for _, c := range codes {
		if id, ok := found[c]; ok {
			ids = append(ids, id)
		} else {
			unknown = append(unknown, c)
		}
	}
	if len(unknown) > 0 {
		return nil, invalid("unknown %s: %s", what, strings.Join(unknown, ", "))
	}
	return ids, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// isExclusionViolation: an EXCLUDE constraint, e.g. overlapping job periods.
func isExclusionViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23P01"
}
