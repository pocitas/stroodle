package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	errNotFound       = errors.New("not found")
	errConflict       = errors.New("conflict")
	errInvalid        = errors.New("invalid data")
	errDisabledDay    = errors.New("day is disabled")
	errAssignedDay    = errors.New("day has an assignment")
	errInactiveTarget = errors.New("inactive employee cannot receive a new assignment")
)

type store struct {
	db *sql.DB
}

func openStore(path string) (*store, error) {
	if path == "" {
		return nil, errors.New("database path is empty")
	}
	dsn := path
	if path == ":memory:" {
		dsn = "file:stroodle-memory?mode=memory&cache=shared"
	} else {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolve database path: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
		uriPath := filepath.ToSlash(abs)
		if volume := filepath.VolumeName(abs); len(volume) == 2 && volume[1] == ':' {
			uriPath = "/" + uriPath
		}
		dsn = (&url.URL{Scheme: "file", Path: uriPath}).String()
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	// A single connection keeps connection-local SQLite pragmas consistent and
	// serializes writes; handlers still use transactions for atomic operations.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect SQLite: %w", err)
	}
	for _, pragma := range []string{"PRAGMA foreign_keys = ON", "PRAGMA busy_timeout = 5000", "PRAGMA journal_mode = WAL"} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("configure SQLite: %w", err)
		}
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize SQLite schema: %w", err)
	}
	if err := addDeletedColumns(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("upgrade SQLite schema: %w", err)
	}
	return &store{db: db}, nil
}

// Deleting only marks rows, so the history of votes and assignments survives.
// The column is added here so that existing databases are upgraded too.
func addDeletedColumns(ctx context.Context, db *sql.DB) error {
	for _, table := range []string{"employees", "months"} {
		var found int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info(?) WHERE name = 'deleted'", table).Scan(&found); err != nil {
			return err
		}
		if found > 0 {
			continue
		}
		if _, err := db.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0 CHECK(deleted IN (0, 1))"); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) close() error {
	return s.db.Close()
}

const schema = `
CREATE TABLE IF NOT EXISTS employees (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE CHECK(length(trim(name)) BETWEEN 1 AND 120),
    active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0, 1)),
    token TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS months (
    month TEXT PRIMARY KEY,
    status TEXT NOT NULL CHECK(status IN ('draft', 'open', 'closed'))
);
CREATE TABLE IF NOT EXISTS disabled_days (
    month TEXT NOT NULL REFERENCES months(month) ON DELETE CASCADE,
    day TEXT NOT NULL,
    PRIMARY KEY(month, day)
);
CREATE TABLE IF NOT EXISTS votes (
    employee_id INTEGER NOT NULL REFERENCES employees(id) ON DELETE CASCADE,
    month TEXT NOT NULL REFERENCES months(month) ON DELETE CASCADE,
    day TEXT NOT NULL,
    choice TEXT NOT NULL CHECK(choice IN ('can', 'if_necessary', 'cannot')),
    PRIMARY KEY(employee_id, day)
);
CREATE TABLE IF NOT EXISTS assignments (
    month TEXT NOT NULL REFERENCES months(month) ON DELETE CASCADE,
    day TEXT NOT NULL,
    employee_id INTEGER NOT NULL REFERENCES employees(id),
    PRIMARY KEY(month, day)
);
CREATE INDEX IF NOT EXISTS votes_by_month_day ON votes(month, day);
CREATE INDEX IF NOT EXISTS assignments_by_employee ON assignments(employee_id);
CREATE INDEX IF NOT EXISTS disabled_days_by_day ON disabled_days(day);
CREATE INDEX IF NOT EXISTS votes_by_day ON votes(day);
CREATE INDEX IF NOT EXISTS assignments_by_day ON assignments(day);
`

// 64 bits keep links short (11 characters) and are still infeasible to guess online.
func newToken() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func validMonth(month string) bool {
	if len(month) != len("2006-01") {
		return false
	}
	t, err := time.Parse("2006-01", month)
	return err == nil && t.Format("2006-01") == month
}

func validDay(day, month string) bool {
	if len(day) != len("2006-01-02") {
		return false
	}
	t, err := time.Parse("2006-01-02", day)
	return err == nil && t.Format("2006-01-02") == day && t.Format("2006-01") == month
}

func (s *store) employeeByToken(ctx context.Context, token string) (int64, error) {
	var id int64
	var active bool
	err := s.db.QueryRowContext(ctx, "SELECT id, active FROM employees WHERE token = ?", token).Scan(&id, &active)
	if errors.Is(err, sql.ErrNoRows) || !active {
		return 0, errNotFound
	}
	return id, err
}

func (s *store) monthExists(ctx context.Context, month string) (string, error) {
	var status string
	// Deleted months stay readable; handlers that modify a month check the flag.
	err := s.db.QueryRowContext(ctx, "SELECT status FROM months WHERE month = ?", month).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNotFound
	}
	return status, err
}

func (s *store) ensureMonth(ctx context.Context, month string) error {
	if !validMonth(month) {
		return errInvalid
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO months(month, status) VALUES (?, 'draft')", month)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return errConflict
		}
		return err
	}
	return nil
}
