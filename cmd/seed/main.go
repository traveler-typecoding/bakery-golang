// Command seed prepares the auth data and creates a login with a role. One
// run does everything, in one transaction:
//
//   - inserts the permission list (auth.Resources x auth.Actions) into
//     auth.permissions, skipping rows that already exist;
//   - creates the built-in super_admin role if missing;
//   - creates the user (employee + login with a bcrypt password) if the
//     username doesn't exist yet;
//   - gives the user the -role role (default super_admin). Roles the user
//     already has are kept.
//
// There is no registration endpoint, so use this to get the first account:
//
//	go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001 -role super_admin
//
// -role can name any existing role (group), e.g. -role staff; create it on
// the Groups page first. Only super_admin is created here if missing.
// For an existing username only -username (and -role) is needed and no
// password is asked, e.g. to promote a user or to insert the permission rows
// of a new resource.
//
// The password is asked for interactively (or read from stdin when piped).
// DATABASE_URL comes from the environment or from .env in the current folder.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"golang.org/x/term"

	"bakery-golang/internal/auth"
	"bakery-golang/internal/database"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run() error {
	username := flag.String("username", "", "login name (required)")
	fullName := flag.String("name", "", "employee full name (required for a new user)")
	employeeNo := flag.String("employee-no", "", "employee number, e.g. EMP-0001 (required for a new user)")
	hireDate := flag.String("hire-date", time.Now().Format(time.DateOnly), "hire date, YYYY-MM-DD")
	role := flag.String("role", auth.RoleSuperAdmin, "role (group) code to give the user, e.g. super_admin or staff")
	flag.Parse()

	// flag stops at the first word that isn't a flag, so "role super_admin"
	// (without the dash) would otherwise be ignored without a word.
	if flag.NArg() > 0 {
		flag.Usage()
		return fmt.Errorf("unexpected argument %q: flags need a dash, e.g. -role super_admin", flag.Arg(0))
	}
	if *username == "" {
		flag.Usage()
		return errors.New("-username is required")
	}
	*role = strings.TrimSpace(*role)
	if *role == "" {
		return errors.New("-role must not be empty")
	}
	hired, err := time.Parse(time.DateOnly, *hireDate)
	if err != nil {
		return fmt.Errorf("-hire-date: %w", err)
	}

	_ = godotenv.Load()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is not set (add it to .env)")
	}

	ctx := context.Background()
	db, err := database.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer db.Close()

	// An existing user keeps their password; ask for one only for a new user.
	var userID int64
	err = db.QueryRow(ctx, `SELECT id FROM auth.users WHERE username = $1`, *username).Scan(&userID)
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check existing user: %w", err)
	}

	// Check the role before asking for a password. super_admin is created by
	// seed() if missing; other roles must exist (Groups page).
	if *role != auth.RoleSuperAdmin {
		var roleExists bool
		if err := db.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM auth.roles WHERE code = $1)`, *role,
		).Scan(&roleExists); err != nil {
			return fmt.Errorf("check role: %w", err)
		}
		if !roleExists {
			return fmt.Errorf("role %q doesn't exist: create it on the Groups page first, or use -role %s", *role, auth.RoleSuperAdmin)
		}
	}

	var newUser *newUserInput
	if !exists {
		if *fullName == "" || *employeeNo == "" {
			flag.Usage()
			return fmt.Errorf("user %q doesn't exist yet: -name and -employee-no are required to create it", *username)
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		newUser = &newUserInput{
			EmployeeNo: *employeeNo, FullName: *fullName, Hired: hired,
			Username: *username, PasswordHash: hash,
		}
	}

	res, err := seed(ctx, db, userID, newUser, *role)
	if err != nil {
		return err
	}
	fmt.Printf("permission list: %d new rows\n", res.NewPermissions)
	switch {
	case !exists:
		fmt.Printf("created user %q (id %d) with role %s\n", *username, res.UserID, *role)
	case res.RoleGranted:
		fmt.Printf("user %q (id %d) already exists; gave it role %s\n", *username, res.UserID, *role)
	default:
		fmt.Printf("user %q (id %d) already exists and already has role %s\n", *username, res.UserID, *role)
	}
	return nil
}

type newUserInput struct {
	EmployeeNo, FullName   string
	Hired                  time.Time
	Username, PasswordHash string
}

type seedResult struct {
	UserID         int64
	NewPermissions int64
	RoleGranted    bool // false if the user already had the role
}

// seed inserts everything in one transaction: all or nothing. If newUser is
// nil, userID is an existing user. The user gets roleCode, which must exist
// unless it is super_admin.
func seed(ctx context.Context, db *pgxpool.Pool, userID int64, newUser *newUserInput, roleCode string) (seedResult, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return seedResult{}, err
	}
	defer tx.Rollback(ctx) // no-op after Commit

	tag, err := tx.Exec(ctx, `
		INSERT INTO auth.permissions (resource, action)
		SELECT r, a FROM unnest($1::text[]) AS r CROSS JOIN unnest($2::text[]) AS a
		ON CONFLICT (resource, action) DO NOTHING`,
		auth.Resources, auth.Actions)
	if err != nil {
		return seedResult{}, fmt.Errorf("insert permissions: %w", err)
	}
	res := seedResult{NewPermissions: tag.RowsAffected()}

	if _, err := tx.Exec(ctx,
		`INSERT INTO auth.roles (code, name) VALUES ($1, 'Super Admin') ON CONFLICT (code) DO NOTHING`,
		auth.RoleSuperAdmin); err != nil {
		return seedResult{}, fmt.Errorf("create %s role: %w", auth.RoleSuperAdmin, err)
	}
	var roleID int64
	err = tx.QueryRow(ctx, `SELECT id FROM auth.roles WHERE code = $1`, roleCode).Scan(&roleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return seedResult{}, fmt.Errorf("role %q doesn't exist", roleCode)
	}
	if err != nil {
		return seedResult{}, fmt.Errorf("find %s role: %w", roleCode, err)
	}

	if newUser != nil {
		if userID, err = createUser(ctx, tx, *newUser); err != nil {
			return seedResult{}, err
		}
	}
	res.UserID = userID

	tag, err = tx.Exec(ctx,
		`INSERT INTO auth.user_roles (user_id, role_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		userID, roleID)
	if err != nil {
		return seedResult{}, fmt.Errorf("grant %s role: %w", roleCode, err)
	}
	res.RoleGranted = tag.RowsAffected() == 1

	if err := tx.Commit(ctx); err != nil {
		return seedResult{}, err
	}
	return res, nil
}

// createUser inserts the employee and its login.
func createUser(ctx context.Context, tx pgx.Tx, u newUserInput) (int64, error) {
	var employeeID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO org.employees (employee_no, full_name, hire_date) VALUES ($1, $2, $3) RETURNING id`,
		u.EmployeeNo, u.FullName, u.Hired,
	).Scan(&employeeID); err != nil {
		return 0, fmt.Errorf("create employee: %w", err)
	}

	var userID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO auth.users (employee_id, username, password_hash) VALUES ($1, $2, $3) RETURNING id`,
		employeeID, u.Username, u.PasswordHash,
	).Scan(&userID); err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}
	return userID, nil
}

// readPassword prompts twice without echo on a terminal, or reads one line
// from stdin when input is piped.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	var password string
	if term.IsTerminal(fd) {
		fmt.Print("Password: ")
		p1, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		fmt.Print("Repeat password: ")
		p2, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		if string(p1) != string(p2) {
			return "", errors.New("passwords do not match")
		}
		password = string(p1)
	} else {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	}

	if err := auth.ValidatePassword(password); err != nil {
		return "", err
	}
	return password, nil
}
