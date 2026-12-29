package main

import (
	"bytes"
	"crypto/subtle"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type server struct {
	store         *store
	web           fs.FS
	adminUsername string
	adminPassword string
}

const maxCredentialBytes = 1024

func newServer(s *store, web fs.FS, username, password string) http.Handler {
	app := &server{store: s, web: web, adminUsername: username, adminPassword: password}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/me", app.handleMe)
	mux.HandleFunc("/api/me", allowOnly(app.handleMe, http.MethodGet))
	mux.HandleFunc("PUT /api/vote", app.handleVote)
	mux.HandleFunc("/api/vote", allowOnly(app.handleVote, http.MethodPut))
	mux.HandleFunc("PUT /api/vote/bulk", app.handleBulkVote)
	mux.HandleFunc("/api/vote/bulk", allowOnly(app.handleBulkVote, http.MethodPut))
	adminMux := http.NewServeMux()
	adminMux.HandleFunc("GET /api/admin/employees", app.handleEmployees)
	adminMux.HandleFunc("POST /api/admin/employees", app.handleEmployees)
	adminMux.HandleFunc("/api/admin/employees", allowOnly(app.handleEmployees, http.MethodGet, http.MethodPost))
	adminMux.HandleFunc("PATCH /api/admin/employees/{id}", app.handleEmployee)
	adminMux.HandleFunc("DELETE /api/admin/employees/{id}", app.handleEmployee)
	adminMux.HandleFunc("/api/admin/employees/{id}", allowOnly(app.handleEmployee, http.MethodPatch, http.MethodDelete))
	adminMux.HandleFunc("POST /api/admin/employees/{id}/token", app.handleEmployeeToken)
	adminMux.HandleFunc("/api/admin/employees/{id}/token", allowOnly(app.handleEmployeeToken, http.MethodPost))
	adminMux.HandleFunc("GET /api/admin/months", app.handleMonths)
	adminMux.HandleFunc("POST /api/admin/months", app.handleMonths)
	adminMux.HandleFunc("/api/admin/months", allowOnly(app.handleMonths, http.MethodGet, http.MethodPost))
	adminMux.HandleFunc("PATCH /api/admin/months/{month}", app.handleMonthStatus)
	adminMux.HandleFunc("/api/admin/months/{month}", allowOnly(app.handleMonthStatus, http.MethodPatch))
	adminMux.HandleFunc("PUT /api/admin/months/{month}/disabled", app.handleDisabledDay)
	adminMux.HandleFunc("/api/admin/months/{month}/disabled", allowOnly(app.handleDisabledDay, http.MethodPut))
	adminMux.HandleFunc("GET /api/admin/months/{month}/overview", app.handleOverview)
	adminMux.HandleFunc("/api/admin/months/{month}/overview", allowOnly(app.handleOverview, http.MethodGet))
	adminMux.HandleFunc("PUT /api/admin/months/{month}/assignments", app.handleAssignments)
	adminMux.HandleFunc("/api/admin/months/{month}/assignments", allowOnly(app.handleAssignments, http.MethodPut))
	adminMux.HandleFunc("GET /api/admin/months/{month}/export", app.handleExport)
	adminMux.HandleFunc("/api/admin/months/{month}/export", allowOnly(app.handleExport, http.MethodGet))
	adminMux.Handle("/api/admin/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	}))
	mux.Handle("/api/admin/", app.adminAuth(adminMux))
	mux.Handle("/api/admin", app.adminAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})))
	mux.Handle("GET /admin.html", app.adminAuth(http.HandlerFunc(app.handleStatic)))
	mux.Handle("HEAD /admin.html", app.adminAuth(http.HandlerFunc(app.handleStatic)))
	mux.Handle("/admin.html", app.adminAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		methodNotAllowed(w, http.MethodGet, http.MethodHead)
	})))
	apiNotFound := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	mux.Handle("/api/", apiNotFound)
	mux.Handle("/api", apiNotFound)
	mux.HandleFunc("/", app.handleStatic)

	crossOrigin := http.NewCrossOriginProtection()
	crossOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin request blocked")
	}))
	return securityHeaders(crossOrigin.Handler(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func allowOnly(handler http.HandlerFunc, methods ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		methodNotAllowed(w, methods...)
	}
}

func constantTimeEqual(a, b string) bool {
	if len(a) > maxCredentialBytes || len(b) > maxCredentialBytes {
		return false
	}
	var left, right [maxCredentialBytes]byte
	copy(left[:], a)
	copy(right[:], b)
	lengthMatches := subtle.ConstantTimeEq(int32(len(a)), int32(len(b)))
	return subtle.ConstantTimeCompare(left[:], right[:])&int(lengthMatches) == 1
}

func (s *server) adminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || !constantTimeEqual(user, s.adminUsername) || !constantTimeEqual(pass, s.adminPassword) {
			w.Header().Set("WWW-Authenticate", `Basic realm="stroodle admin", charset="UTF-8"`)
			writeError(w, http.StatusUnauthorized, "admin authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func closeRows(rows *sql.Rows) error {
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	return rows.Close()
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func methodNotAllowed(w http.ResponseWriter, methods ...string) {
	w.Header().Set("Allow", strings.Join(methods, ", "))
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		return fmt.Errorf("content type must be application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil || !utf8.Valid(body) {
		return errors.New("invalid request body")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain one JSON value")
		}
		return err
	}
	return nil
}

func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		methodNotAllowed(w, http.MethodGet, http.MethodHead)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "." || name == "" {
		name = "index.html"
	}
	if name == "admin.html" && r.URL.EscapedPath() != "/admin.html" {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(strings.ToLower(name), ".go") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.web, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	contentType := http.DetectContentType(data)
	if ext := path.Ext(name); ext != "" {
		if known := mimeType(ext); known != "" {
			contentType = known
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func mimeType(extension string) string {
	switch strings.ToLower(extension) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	default:
		return ""
	}
}

func bearerToken(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(value) > 7 && strings.EqualFold(value[:7], "Bearer ") {
		return strings.TrimSpace(value[7:])
	}
	return value
}

func (s *server) authenticateEmployee(r *http.Request) (int64, error) {
	token := bearerToken(r)
	if token == "" {
		return 0, errNotFound
	}
	return s.store.employeeByToken(r.Context(), token)
}

type meMonth struct {
	Month        string            `json:"month"`
	DisabledDays []string          `json:"disabled_days"`
	Votes        map[string]string `json:"votes"`
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	id, err := s.authenticateEmployee(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "valid employee authorization required")
		return
	}
	var name string
	if err := s.store.db.QueryRowContext(r.Context(), "SELECT name FROM employees WHERE id = ?", id).Scan(&name); err != nil {
		writeError(w, http.StatusUnauthorized, "valid employee authorization required")
		return
	}
	rows, err := s.store.db.QueryContext(r.Context(), "SELECT month FROM months WHERE status = 'open' AND deleted = 0 ORDER BY month")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load months")
		return
	}
	openMonths := make([]string, 0)
	for rows.Next() {
		var month string
		if err := rows.Scan(&month); err != nil {
			_ = rows.Close()
			writeError(w, http.StatusInternalServerError, "could not load months")
			return
		}
		openMonths = append(openMonths, month)
	}
	if err := closeRows(rows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load months")
		return
	}
	months := make([]meMonth, 0)
	for _, month := range openMonths {
		item := meMonth{Month: month, DisabledDays: []string{}, Votes: map[string]string{}}
		disabledRows, err := s.store.db.QueryContext(r.Context(), "SELECT day FROM disabled_days WHERE month = ? ORDER BY day", month)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load disabled days")
			return
		}
		for disabledRows.Next() {
			var day string
			if err := disabledRows.Scan(&day); err != nil {
				_ = disabledRows.Close()
				writeError(w, http.StatusInternalServerError, "could not load disabled days")
				return
			}
			item.DisabledDays = append(item.DisabledDays, day)
		}
		if err := closeRows(disabledRows); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load disabled days")
			return
		}
		voteRows, err := s.store.db.QueryContext(r.Context(), "SELECT day, choice FROM votes WHERE employee_id = ? AND month = ? ORDER BY day", id, month)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load votes")
			return
		}
		for voteRows.Next() {
			var day, choice string
			if err := voteRows.Scan(&day, &choice); err != nil {
				_ = voteRows.Close()
				writeError(w, http.StatusInternalServerError, "could not load votes")
				return
			}
			item.Votes[day] = choice
		}
		if err := closeRows(voteRows); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load votes")
			return
		}
		months = append(months, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "months": months})
}

type voteRequest struct {
	Day    string  `json:"day"`
	Choice *string `json:"choice"`
}

func (s *server) handleVote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		methodNotAllowed(w, http.MethodPut)
		return
	}
	id, err := s.authenticateEmployee(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "valid employee authorization required")
		return
	}
	var req voteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	month := ""
	if len(req.Day) >= 7 {
		month = req.Day[:7]
	}
	if !validMonth(month) || !validDay(req.Day, month) || req.Choice == nil ||
		(*req.Choice != "" && *req.Choice != "can" && *req.Choice != "if_necessary" && *req.Choice != "cannot") {
		writeError(w, http.StatusBadRequest, "invalid day or choice")
		return
	}
	tx, err := s.store.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save vote")
		return
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(r.Context(), "SELECT status FROM months WHERE month = ? AND deleted = 0", month).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save vote")
		return
	}
	if status != "open" {
		writeError(w, http.StatusConflict, "month is closed")
		return
	}
	var disabled int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM disabled_days WHERE month = ? AND day = ?", month, req.Day).Scan(&disabled); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save vote")
		return
	}
	if disabled > 0 {
		writeError(w, http.StatusConflict, "day is disabled")
		return
	}
	if *req.Choice == "" {
		_, err = tx.ExecContext(r.Context(), "DELETE FROM votes WHERE employee_id = ? AND day = ?", id, req.Day)
	} else {
		_, err = tx.ExecContext(r.Context(), `INSERT INTO votes(employee_id, month, day, choice) VALUES (?, ?, ?, ?)
			ON CONFLICT(employee_id, day) DO UPDATE SET month = excluded.month, choice = excluded.choice`, id, month, req.Day, *req.Choice)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save vote")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save vote")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleBulkVote marks every enabled day of an open month as unavailable,
// or with an empty choice removes all answers in the month.
func (s *server) handleBulkVote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		methodNotAllowed(w, http.MethodPut)
		return
	}
	id, err := s.authenticateEmployee(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "valid employee authorization required")
		return
	}
	var req struct {
		Month  string  `json:"month"`
		Choice *string `json:"choice"`
	}
	if err := decodeJSON(w, r, &req); err != nil || !validMonth(req.Month) ||
		req.Choice == nil || (*req.Choice != "" && *req.Choice != "cannot") {
		writeError(w, http.StatusBadRequest, "invalid month or choice")
		return
	}
	tx, err := s.store.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save votes")
		return
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(r.Context(), "SELECT status FROM months WHERE month = ? AND deleted = 0", req.Month).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save votes")
		return
	}
	if status != "open" {
		writeError(w, http.StatusConflict, "month is closed")
		return
	}
	first, _ := time.Parse("2006-01", req.Month)
	if *req.Choice == "" {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM votes WHERE employee_id = ? AND month = ?", id, req.Month); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save votes")
			return
		}
	}
	for date := first; *req.Choice == "cannot" && date.Month() == first.Month(); date = date.AddDate(0, 0, 1) {
		day := date.Format("2006-01-02")
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO votes(employee_id, month, day, choice)
			SELECT ?, ?, ?, 'cannot' WHERE NOT EXISTS (SELECT 1 FROM disabled_days WHERE month = ? AND day = ?)
			ON CONFLICT(employee_id, day) DO UPDATE SET choice = excluded.choice`, id, req.Month, day, req.Month, day); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save votes")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save votes")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type employee struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Token  string `json:"token"`
}

func (s *server) handleEmployees(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.db.QueryContext(r.Context(), "SELECT id, name, active, token FROM employees WHERE deleted = 0 ORDER BY name, id")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load employees")
			return
		}
		employees := make([]employee, 0)
		for rows.Next() {
			var e employee
			if err := rows.Scan(&e.ID, &e.Name, &e.Active, &e.Token); err != nil {
				_ = rows.Close()
				writeError(w, http.StatusInternalServerError, "could not load employees")
				return
			}
			employees = append(employees, e)
		}
		if err := closeRows(rows); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load employees")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"employees": employees})
	case http.MethodPost:
		var req struct {
			Name string `json:"name"`
		}
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON request")
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if len([]rune(req.Name)) == 0 || len([]rune(req.Name)) > 120 {
			writeError(w, http.StatusBadRequest, "name must contain 1 to 120 characters")
			return
		}
		token, err := newToken()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate employee token")
			return
		}
		result, err := s.store.db.ExecContext(r.Context(), "INSERT INTO employees(name, active, token) VALUES (?, 1, ?)", req.Name, token)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed: employees.name") {
				writeError(w, http.StatusConflict, "employee name already exists")
				return
			}
			writeError(w, http.StatusInternalServerError, "could not create employee")
			return
		}
		id, _ := result.LastInsertId()
		writeJSON(w, http.StatusCreated, employee{ID: id, Name: req.Name, Active: true, Token: token})
	default:
		methodNotAllowed(w, http.MethodGet, http.MethodPost)
	}
}

func (s *server) handleEmployee(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid employee id")
		return
	}
	var result sql.Result
	if r.Method == http.MethodDelete {
		// Renaming frees the unique name for a new employee.
		result, err = s.store.db.ExecContext(r.Context(), `UPDATE employees
			SET deleted = 1, active = 0, name = substr(name, 1, 90) || ' (deleted #' || id || ')'
			WHERE id = ? AND deleted = 0`, id)
	} else {
		var req struct {
			Active *bool `json:"active"`
		}
		if err := decodeJSON(w, r, &req); err != nil || req.Active == nil {
			writeError(w, http.StatusBadRequest, "active is required")
			return
		}
		result, err = s.store.db.ExecContext(r.Context(), "UPDATE employees SET active = ? WHERE id = ? AND deleted = 0", *req.Active, id)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update employee")
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		writeError(w, http.StatusNotFound, "employee not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleEmployeeToken(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid employee id")
		return
	}
	token, err := newToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not generate employee token")
		return
	}
	result, err := s.store.db.ExecContext(r.Context(), "UPDATE employees SET token = ? WHERE id = ? AND deleted = 0", token, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not regenerate employee token")
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		writeError(w, http.StatusNotFound, "employee not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

type monthInfo struct {
	Month   string `json:"month"`
	Status  string `json:"status"`
	Deleted bool   `json:"deleted"`
}

func (s *server) handleMonths(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.db.QueryContext(r.Context(), "SELECT month, status, deleted FROM months ORDER BY deleted, month")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load months")
			return
		}
		months := make([]monthInfo, 0)
		for rows.Next() {
			var m monthInfo
			if err := rows.Scan(&m.Month, &m.Status, &m.Deleted); err != nil {
				_ = rows.Close()
				writeError(w, http.StatusInternalServerError, "could not load months")
				return
			}
			months = append(months, m)
		}
		if err := closeRows(rows); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load months")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"months": months})
	case http.MethodPost:
		var req struct {
			Month string `json:"month"`
		}
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON request")
			return
		}
		if !validMonth(req.Month) {
			writeError(w, http.StatusBadRequest, "month must use YYYY-MM format")
			return
		}
		if err := s.store.ensureMonth(r.Context(), req.Month); errors.Is(err, errConflict) {
			writeError(w, http.StatusConflict, "month already exists")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "could not create month")
			return
		}
		writeJSON(w, http.StatusCreated, monthInfo{Month: req.Month, Status: "draft"})
	default:
		methodNotAllowed(w, http.MethodGet, http.MethodPost)
	}
}

func (s *server) handleMonthStatus(w http.ResponseWriter, r *http.Request) {
	month := r.PathValue("month")
	if !validMonth(month) {
		writeError(w, http.StatusBadRequest, "invalid month")
		return
	}
	var req struct {
		Status  string `json:"status"`
		Deleted *bool  `json:"deleted"`
	}
	if err := decodeJSON(w, r, &req); err != nil ||
		(req.Deleted == nil && req.Status != "draft" && req.Status != "open" && req.Status != "closed") ||
		(req.Deleted != nil && req.Status != "") {
		writeError(w, http.StatusBadRequest, "either deleted or a status of draft, open, or closed is required")
		return
	}
	if req.Deleted != nil {
		result, err := s.store.db.ExecContext(r.Context(), "UPDATE months SET deleted = ? WHERE month = ?", *req.Deleted, month)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not update month")
			return
		}
		if count, _ := result.RowsAffected(); count == 0 {
			writeError(w, http.StatusNotFound, "month not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	tx, err := s.store.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update month")
		return
	}
	defer tx.Rollback()
	var current string
	var deleted bool
	if err := tx.QueryRowContext(r.Context(), "SELECT status, deleted FROM months WHERE month = ?", month).Scan(&current, &deleted); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update month")
		return
	}
	if deleted {
		writeError(w, http.StatusConflict, "month is deleted")
		return
	}
	allowed := current == req.Status ||
		(current == "draft" && req.Status == "open") ||
		(current == "open" && req.Status == "closed") ||
		(current == "closed" && req.Status == "open")
	if !allowed {
		writeError(w, http.StatusConflict, "month status transition is not allowed")
		return
	}
	result, err := tx.ExecContext(r.Context(), "UPDATE months SET status = ? WHERE month = ? AND status = ?", req.Status, month, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update month")
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		writeError(w, http.StatusConflict, "month status changed concurrently")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update month")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleDisabledDay(w http.ResponseWriter, r *http.Request) {
	month := r.PathValue("month")
	if !validMonth(month) {
		writeError(w, http.StatusBadRequest, "invalid month")
		return
	}
	if r.Method != http.MethodPut {
		methodNotAllowed(w, http.MethodPut)
		return
	}
	var req struct {
		Day      string `json:"day"`
		Disabled *bool  `json:"disabled"`
	}
	if err := decodeJSON(w, r, &req); err != nil || !validDay(req.Day, month) || req.Disabled == nil {
		writeError(w, http.StatusBadRequest, "day must be a date in the requested month")
		return
	}
	tx, err := s.store.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update disabled day")
		return
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(r.Context(), "SELECT status FROM months WHERE month = ? AND deleted = 0", month).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update disabled day")
		return
	}
	if status != "draft" {
		writeError(w, http.StatusConflict, "disabled days can only be changed in draft months")
		return
	}
	if *req.Disabled {
		var assigned int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM assignments WHERE month = ? AND day = ?", month, req.Day).Scan(&assigned); err != nil {
			writeError(w, http.StatusInternalServerError, "could not update disabled day")
			return
		}
		if assigned > 0 {
			writeError(w, http.StatusConflict, "cannot disable a day with an assignment")
			return
		}
		if _, err := tx.ExecContext(r.Context(), "INSERT OR IGNORE INTO disabled_days(month, day) VALUES (?, ?)", month, req.Day); err != nil {
			writeError(w, http.StatusInternalServerError, "could not update disabled day")
			return
		}
	} else if _, err := tx.ExecContext(r.Context(), "DELETE FROM disabled_days WHERE month = ? AND day = ?", month, req.Day); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update disabled day")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update disabled day")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Deleted employees are listed only when assigned in the month, so their name can still be shown.
type overviewEmployee struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Deleted bool   `json:"deleted"`
}

func (s *server) handleOverview(w http.ResponseWriter, r *http.Request) {
	month := r.PathValue("month")
	if !validMonth(month) {
		writeError(w, http.StatusBadRequest, "invalid month")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	status, err := s.store.monthExists(r.Context(), month)
	if errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load month")
		return
	}
	disabledDays := make([]string, 0)
	disabledRows, err := s.store.db.QueryContext(r.Context(), "SELECT day FROM disabled_days WHERE month = ? ORDER BY day", month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load disabled days")
		return
	}
	for disabledRows.Next() {
		var day string
		if err := disabledRows.Scan(&day); err != nil {
			_ = disabledRows.Close()
			writeError(w, http.StatusInternalServerError, "could not load disabled days")
			return
		}
		disabledDays = append(disabledDays, day)
	}
	if err := closeRows(disabledRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load disabled days")
		return
	}
	employees := make([]overviewEmployee, 0)
	employeeRows, err := s.store.db.QueryContext(r.Context(), `SELECT e.id, e.name, e.active, e.deleted
		FROM employees e
		WHERE e.active = 1 OR EXISTS (
			SELECT 1 FROM assignments a WHERE a.month = ? AND a.employee_id = e.id
		)
		ORDER BY e.name, e.id`, month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load employees")
		return
	}
	for employeeRows.Next() {
		var e overviewEmployee
		if err := employeeRows.Scan(&e.ID, &e.Name, &e.Active, &e.Deleted); err != nil {
			_ = employeeRows.Close()
			writeError(w, http.StatusInternalServerError, "could not load employees")
			return
		}
		employees = append(employees, e)
	}
	if err := closeRows(employeeRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load employees")
		return
	}
	votes := make(map[string]map[int64]string)
	voteRows, err := s.store.db.QueryContext(r.Context(), `SELECT v.day, v.employee_id, v.choice
		FROM votes v JOIN employees e ON e.id = v.employee_id
		WHERE v.month = ? AND (e.active = 1 OR EXISTS (
			SELECT 1 FROM assignments a WHERE a.month = ? AND a.employee_id = e.id
		))
		ORDER BY v.day, v.employee_id`, month, month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load votes")
		return
	}
	for voteRows.Next() {
		var day, choice string
		var employeeID int64
		if err := voteRows.Scan(&day, &employeeID, &choice); err != nil {
			_ = voteRows.Close()
			writeError(w, http.StatusInternalServerError, "could not load votes")
			return
		}
		if votes[day] == nil {
			votes[day] = make(map[int64]string)
		}
		votes[day][employeeID] = choice
	}
	if err := closeRows(voteRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load votes")
		return
	}
	assignments := make(map[string]int64)
	assignmentRows, err := s.store.db.QueryContext(r.Context(), "SELECT day, employee_id FROM assignments WHERE month = ? ORDER BY day", month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load assignments")
		return
	}
	for assignmentRows.Next() {
		var day string
		var employeeID int64
		if err := assignmentRows.Scan(&day, &employeeID); err != nil {
			_ = assignmentRows.Close()
			writeError(w, http.StatusInternalServerError, "could not load assignments")
			return
		}
		assignments[day] = employeeID
	}
	if err := closeRows(assignmentRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load assignments")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"month": month, "status": status, "disabled_days": disabledDays,
		"employees": employees, "votes": votes, "assignments": assignments,
	})
}

func (s *server) handleAssignments(w http.ResponseWriter, r *http.Request) {
	month := r.PathValue("month")
	if !validMonth(month) {
		writeError(w, http.StatusBadRequest, "invalid month")
		return
	}
	if r.Method != http.MethodPut {
		methodNotAllowed(w, http.MethodPut)
		return
	}
	// employee_id 0 removes the assignment of the day.
	var req struct {
		Day        string `json:"day"`
		EmployeeID *int64 `json:"employee_id"`
	}
	if err := decodeJSON(w, r, &req); err != nil || !validDay(req.Day, month) || req.EmployeeID == nil || *req.EmployeeID < 0 {
		writeError(w, http.StatusBadRequest, "a day of the month and an employee_id are required")
		return
	}
	id := *req.EmployeeID
	tx, err := s.store.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update assignments")
		return
	}
	defer tx.Rollback()
	var status string
	if err := tx.QueryRowContext(r.Context(), "SELECT status FROM months WHERE month = ? AND deleted = 0", month).Scan(&status); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update assignments")
		return
	}
	if status != "closed" {
		writeError(w, http.StatusConflict, "assignments can only be changed in closed months")
		return
	}
	if id == 0 {
		_, err = tx.ExecContext(r.Context(), "DELETE FROM assignments WHERE month = ? AND day = ?", month, req.Day)
	} else {
		var disabled int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM disabled_days WHERE month = ? AND day = ?", month, req.Day).Scan(&disabled); err != nil {
			writeError(w, http.StatusInternalServerError, "could not update assignments")
			return
		}
		if disabled > 0 {
			writeError(w, http.StatusConflict, "cannot assign a disabled day")
			return
		}
		var active, assigned bool
		if err := tx.QueryRowContext(r.Context(), `SELECT active, EXISTS (
			SELECT 1 FROM assignments WHERE day = ? AND employee_id = employees.id
		) FROM employees WHERE id = ?`, req.Day, id).Scan(&active, &assigned); errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusBadRequest, "assignment references an unknown employee")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "could not update assignments")
			return
		}
		if !active && !assigned {
			writeError(w, http.StatusConflict, "inactive employees cannot receive new assignments")
			return
		}
		_, err = tx.ExecContext(r.Context(), `INSERT INTO assignments(month, day, employee_id) VALUES (?, ?, ?)
			ON CONFLICT(month, day) DO UPDATE SET employee_id = excluded.employee_id`, month, req.Day, id)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update assignments")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update assignments")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) handleExport(w http.ResponseWriter, r *http.Request) {
	month := r.PathValue("month")
	if !validMonth(month) {
		writeError(w, http.StatusBadRequest, "invalid month")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	if _, err := s.store.monthExists(r.Context(), month); errors.Is(err, errNotFound) {
		writeError(w, http.StatusNotFound, "month not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load month")
		return
	}
	employees := make([]overviewEmployee, 0)
	employeeRows, err := s.store.db.QueryContext(r.Context(), `SELECT e.id, e.name, e.active, e.deleted
		FROM employees e
		WHERE e.active = 1 OR EXISTS (
			SELECT 1 FROM assignments a WHERE a.month = ? AND a.employee_id = e.id
		)
		ORDER BY e.name, e.id`, month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	names := make(map[int64]string)
	for employeeRows.Next() {
		var e overviewEmployee
		if err := employeeRows.Scan(&e.ID, &e.Name, &e.Active, &e.Deleted); err != nil {
			_ = employeeRows.Close()
			writeError(w, http.StatusInternalServerError, "could not export month")
			return
		}
		names[e.ID] = e.Name
		if !e.Deleted {
			employees = append(employees, e)
		}
	}
	if err := closeRows(employeeRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	votes := make(map[string]map[int64]string)
	voteRows, err := s.store.db.QueryContext(r.Context(), `SELECT v.day, v.employee_id, v.choice
		FROM votes v JOIN employees e ON e.id = v.employee_id
		WHERE v.month = ? AND (e.active = 1 OR EXISTS (
			SELECT 1 FROM assignments a WHERE a.month = ? AND a.employee_id = e.id
		))`, month, month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	for voteRows.Next() {
		var day, choice string
		var employeeID int64
		if err := voteRows.Scan(&day, &employeeID, &choice); err != nil {
			_ = voteRows.Close()
			writeError(w, http.StatusInternalServerError, "could not export month")
			return
		}
		if votes[day] == nil {
			votes[day] = make(map[int64]string)
		}
		votes[day][employeeID] = choice
	}
	if err := closeRows(voteRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	assignments := make(map[string]int64)
	assignmentRows, err := s.store.db.QueryContext(r.Context(), "SELECT day, employee_id FROM assignments WHERE month = ?", month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	for assignmentRows.Next() {
		var day string
		var id int64
		if err := assignmentRows.Scan(&day, &id); err != nil {
			_ = assignmentRows.Close()
			writeError(w, http.StatusInternalServerError, "could not export month")
			return
		}
		assignments[day] = id
	}
	if err := closeRows(assignmentRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	disabled := make(map[string]bool)
	disabledRows, err := s.store.db.QueryContext(r.Context(), "SELECT day FROM disabled_days WHERE month = ?", month)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	for disabledRows.Next() {
		var day string
		if err := disabledRows.Scan(&day); err != nil {
			_ = disabledRows.Close()
			writeError(w, http.StatusInternalServerError, "could not export month")
			return
		}
		disabled[day] = true
	}
	if err := closeRows(disabledRows); err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	var body bytes.Buffer
	body.Write([]byte{0xef, 0xbb, 0xbf})
	csvWriter := csv.NewWriter(&body)
	header := []string{"day", "assigned"}
	for _, e := range employees {
		header = append(header, csvSafe(e.Name))
	}
	if err := csvWriter.Write(header); err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	firstDay, _ := time.Parse("2006-01", month)
	for offset := 0; offset < firstDay.AddDate(0, 1, 0).AddDate(0, 0, -1).Day(); offset++ {
		day := firstDay.AddDate(0, 0, offset).Format("2006-01-02")
		assignedName := ""
		if id := assignments[day]; id != 0 && !disabled[day] {
			assignedName = names[id]
		}
		record := []string{day, csvSafe(assignedName)}
		for _, e := range employees {
			if disabled[day] {
				record = append(record, "")
			} else {
				record = append(record, votes[day][e.ID])
			}
		}
		if err := csvWriter.Write(record); err != nil {
			writeError(w, http.StatusInternalServerError, "could not export month")
			return
		}
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not export month")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="stroodle-`+month+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body.Bytes())
}

func csvSafe(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", []rune(trimmed)[0]) {
		return "'" + value
	}
	return value
}
