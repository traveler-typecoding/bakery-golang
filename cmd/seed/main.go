// Command seed creates the first owner login: an employee, a user with a
// bcrypt password, and the "owner" role (created if missing). There is no
// registration endpoint, so use this to get the first account. Safe to run
// again: if the username already exists it does nothing.
//
//	go run ./cmd/seed -username owner -name "Hans Kristian" -employee-no EMP-0001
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

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"golang.org/x/term"

	"bakery-golang/internal/auth"
	"bakery-golang/internal/database"
)

const minPasswordLen = 8

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run() error {
	username := flag.String("username", "", "login name (required)")
	fullName := flag.String("name", "", "employee full name (required)")
	employeeNo := flag.String("employee-no", "", "employee number, e.g. EMP-0001 (required)")
	hireDate := flag.String("hire-date", time.Now().Format(time.DateOnly), "hire date, YYYY-MM-DD")
	flag.Parse()

	if *username == "" || *fullName == "" || *employeeNo == "" {
		flag.Usage()
		return errors.New("-username, -name and -employee-no are required")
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

	// Re-runnable: leave an existing account untouched, before asking for a password.
	var exists bool
	if err := db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM auth.users WHERE username = $1)`, *username,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check existing user: %w", err)
	}
	if exists {
		fmt.Printf("user %q already exists, nothing to do\n", *username)
		return nil
	}

	password, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}

	userID, err := createOwner(ctx, db, *employeeNo, *fullName, hired, *username, hash)
	if err != nil {
		return err
	}
	fmt.Printf("created user %q (id %d) with role owner\n", *username, userID)
	return nil
}

// createOwner inserts everything in one transaction: all or nothing.
func createOwner(ctx context.Context, db *pgxpool.Pool, employeeNo, fullName string, hired time.Time, username, passwordHash string) (int64, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) // no-op after Commit

	if _, err := tx.Exec(ctx,
		`INSERT INTO auth.roles (code, name) VALUES ('owner', 'Owner') ON CONFLICT (code) DO NOTHING`); err != nil {
		return 0, fmt.Errorf("create owner role: %w", err)
	}
	var roleID int64
	if err := tx.QueryRow(ctx, `SELECT id FROM auth.roles WHERE code = 'owner'`).Scan(&roleID); err != nil {
		return 0, fmt.Errorf("find owner role: %w", err)
	}

	var employeeID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO org.employees (employee_no, full_name, hire_date) VALUES ($1, $2, $3) RETURNING id`,
		employeeNo, fullName, hired,
	).Scan(&employeeID); err != nil {
		return 0, fmt.Errorf("create employee: %w", err)
	}

	var userID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO auth.users (employee_id, username, password_hash) VALUES ($1, $2, $3) RETURNING id`,
		employeeID, username, passwordHash,
	).Scan(&userID); err != nil {
		return 0, fmt.Errorf("create user: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO auth.user_roles (user_id, role_id) VALUES ($1, $2)`, userID, roleID); err != nil {
		return 0, fmt.Errorf("grant owner role: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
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

	if len(password) < minPasswordLen {
		return "", fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	if len(password) > 72 {
		return "", errors.New("password must be at most 72 bytes (bcrypt limit)")
	}
	return password, nil
}
