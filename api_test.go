package main

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type testApp struct {
	handler http.Handler
	store   *store
}

func newTestApp(t *testing.T) testApp {
	t.Helper()
	db, err := openStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	web := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>home</html>")},
		"admin.html": &fstest.MapFile{Data: []byte("<html>admin</html>")},
		"app.css":    &fstest.MapFile{Data: []byte("body{}")},
	}
	return testApp{handler: newServer(db, web, "admin", "secret"), store: db}
}

func (a testApp) request(method, path, body, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		if auth == "admin" {
			req.SetBasicAuth("admin", "secret")
		} else {
			req.Header.Set("Authorization", auth)
		}
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec
}

func adminRequest(a testApp, method, path, body string) *httptest.ResponseRecorder {
	return a.request(method, path, body, "admin")
}

func createEmployee(t *testing.T, a testApp, name string) employee {
	t.Helper()
	rec := adminRequest(a, http.MethodPost, "/api/admin/employees", `{"name":`+mustJSON(t, name)+`}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create employee: status %d, body %s", rec.Code, rec.Body.String())
	}
	var e employee
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAdminAuthenticationAndSecurityHeaders(t *testing.T) {
	a := newTestApp(t)
	for _, path := range []string{"/admin.html", "/api/admin/employees"} {
		rec := a.request(http.MethodGet, path, "", "")
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("unauthenticated %s: got %d", path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s error is not JSON: %q", path, rec.Header().Get("Content-Type"))
		}
	}
	for _, path := range []string{"/", "/app.css", "/admin.html"} {
		rec := a.request(http.MethodGet, path, "", "admin")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: got %d", path, rec.Code)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'self'" {
			t.Errorf("CSP on %s = %q", path, got)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("Referrer-Policy on %s = %q", path, got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control on %s = %q", path, got)
		}
	}
	alias := a.request(http.MethodGet, "/foo%2f..%2fadmin.html", "", "")
	if alias.Code == http.StatusOK && strings.Contains(alias.Body.String(), "admin") {
		t.Fatal("noncanonical static path exposed admin.html without authentication")
	}
	rec := a.request(http.MethodPost, "/api/me", "", "")
	if rec.Code != http.StatusMethodNotAllowed || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("wrong-method response: status=%d content-type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
	crossSite := httptest.NewRequest(http.MethodPut, "/api/vote", strings.NewReader(`{"day":"2027-01-01","choice":"can"}`))
	crossSite.Header.Set("Content-Type", "application/json")
	crossSite.Header.Set("Origin", "https://attacker.example")
	blocked := httptest.NewRecorder()
	a.handler.ServeHTTP(blocked, crossSite)
	if blocked.Code != http.StatusForbidden || !strings.Contains(blocked.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("cross-origin write was not blocked: %d %s", blocked.Code, blocked.Body.String())
	}
	e := createEmployee(t, a, "Unique")
	rawToken, err := base64.RawURLEncoding.DecodeString(e.Token)
	if err != nil || len(rawToken) < 8 {
		t.Fatalf("employee token does not have 64 bits of entropy: %v", err)
	}
	duplicate := adminRequest(a, http.MethodPost, "/api/admin/employees", `{"name":"Unique"}`)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate employee name status %d: %s", duplicate.Code, duplicate.Body.String())
	}
	regen := adminRequest(a, http.MethodPost, "/api/admin/employees/not-an-id/token", "")
	if regen.Code != http.StatusBadRequest {
		t.Fatalf("route must use numeric path ID, got %d: %s", regen.Code, regen.Body.String())
	}
	regen = adminRequest(a, http.MethodPost, "/api/admin/employees/1/token", "")
	if regen.Code != http.StatusOK {
		t.Fatalf("regenerate employee token: %d %s", regen.Code, regen.Body.String())
	}
	var next map[string]string
	if err := json.Unmarshal(regen.Body.Bytes(), &next); err != nil || next["token"] == e.Token {
		t.Fatalf("token was not regenerated: %s", regen.Body.String())
	}
	if rec := a.request(http.MethodGet, "/api/me", "", "Bearer "+e.Token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token still works: %d", rec.Code)
	}
	if rec := a.request(http.MethodGet, "/api/me", "", "Bearer "+next["token"]); rec.Code != http.StatusOK {
		t.Fatalf("new token rejected: %d", rec.Code)
	}
}

func TestStrictJSONAndBodyLimit(t *testing.T) {
	a := newTestApp(t)
	for _, body := range []string{
		`{"name":"Ada","unexpected":true}`,
		`{"name":"Ada"} {"name":"Grace"}`,
		strings.Repeat(" ", (1<<20)+1),
	} {
		rec := adminRequest(a, http.MethodPost, "/api/admin/employees", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("invalid request accepted: status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
}

func TestDisabledAssignmentInvariants(t *testing.T) {
	a := newTestApp(t)
	e := createEmployee(t, a, "Assigned")
	adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-05"}`)
	if _, err := a.store.db.Exec("INSERT INTO assignments(month, day, employee_id) VALUES ('2027-05', '2027-05-03', ?)", e.ID); err != nil {
		t.Fatal(err)
	}
	rec := adminRequest(a, http.MethodPut, "/api/admin/months/2027-05/disabled", `{"day":"2027-05-03","disabled":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("assigned day was disabled: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-05/disabled", `{"day":"2027-05-04","disabled":true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("disable unassigned day: %d %s", rec.Code, rec.Body.String())
	}
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-05", `{"status":"open"}`)
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-05", `{"status":"closed"}`)
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-05/assignments", `{"day":"2027-05-04","employee_id":`+mustJSON(t, e.ID)+`}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("assignment on disabled day accepted: %d %s", rec.Code, rec.Body.String())
	}
	var disabled int
	if err := a.store.db.QueryRow("SELECT count(*) FROM disabled_days WHERE month = '2027-05' AND day = '2027-05-03'").Scan(&disabled); err != nil {
		t.Fatal(err)
	}
	if disabled != 0 {
		t.Fatal("assigned date became disabled after rejection")
	}
	var assignedID int64
	if err := a.store.db.QueryRow("SELECT employee_id FROM assignments WHERE month = '2027-05' AND day = '2027-05-03'").Scan(&assignedID); err != nil {
		t.Fatal(err)
	}
	if assignedID != e.ID {
		t.Fatalf("assignment after rejected disable = %d, want %d", assignedID, e.ID)
	}
}

func TestMonthLifecycleAndVoterIsolation(t *testing.T) {
	a := newTestApp(t)
	e := createEmployee(t, a, "Ada")
	token := "Bearer " + e.Token
	rec := adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-02"}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"status":"draft"`) {
		t.Fatalf("create month: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodGet, "/api/me", "", token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"months":[]`) {
		t.Fatalf("draft visible to voter: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-02/disabled", `{"day":"2027-02-01","disabled":true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("disable draft day: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPatch, "/api/admin/months/2027-02", `{"status":"open"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("open month: %d %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodPut, "/api/vote", `{"day":"2027-02-01","choice":"can"}`, token)
	if rec.Code != http.StatusConflict {
		t.Fatalf("vote on disabled date: %d %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodPut, "/api/vote", `{"day":"2027-02-02","choice":"if_necessary"}`, token)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("vote on enabled date: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPatch, "/api/admin/months/2027-02", `{"status":"closed"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("close month: %d %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodGet, "/api/me", "", token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"months":[]`) {
		t.Fatalf("closed month should not appear to voter: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPatch, "/api/admin/months/2027-02", `{"status":"open"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("reopen month: %d %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodGet, "/api/me", "", token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"2027-02-02":"if_necessary"`) ||
		!strings.Contains(rec.Body.String(), `"disabled_days":["2027-02-01"]`) ||
		strings.Contains(rec.Body.String(), `"assignments"`) {
		t.Fatalf("voter response has wrong scope: %d %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodGet, "/api/me", "", "******")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status %d", rec.Code)
	}
	if _, err := a.store.db.Exec("UPDATE employees SET active = 0 WHERE id = ?", e.ID); err != nil {
		t.Fatal(err)
	}
	rec = a.request(http.MethodGet, "/api/me", "", token)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("inactive token status %d", rec.Code)
	}
}

func TestClosedAssignmentsAtomicAndInactiveRetention(t *testing.T) {
	a := newTestApp(t)
	employee := createEmployee(t, a, "Employee")
	if rec := adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-03"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create month: %d %s", rec.Code, rec.Body.String())
	}
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-03", `{"status":"open"}`)
	rec := adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-01","employee_id":1}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("assign in open month: %d %s", rec.Code, rec.Body.String())
	}
	rec = a.request(http.MethodPut, "/api/vote", `{"day":"2027-03-01","choice":"cannot"}`, "Bearer "+employee.Token)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("vote before planning: %d %s", rec.Code, rec.Body.String())
	}
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-03", `{"status":"closed"}`)
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-01","employee_id":`+mustJSON(t, employee.ID)+`}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("assign active employee: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := a.store.db.Exec("UPDATE employees SET active = 0 WHERE id = ?", employee.ID); err != nil {
		t.Fatal(err)
	}
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-02","employee_id":`+mustJSON(t, employee.ID)+`}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("new assignment to inactive employee: %d %s", rec.Code, rec.Body.String())
	}
	assertAssignment(t, a, "2027-03-01", employee.ID)
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-01","employee_id":99999}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid replacement: %d %s", rec.Code, rec.Body.String())
	}
	assertAssignment(t, a, "2027-03-01", employee.ID)
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-01","employee_id":`+mustJSON(t, employee.ID)+`}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("retain inactive assignment explicitly: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodGet, "/api/admin/months/2027-03/overview", "")
	var overview struct {
		Employees []overviewEmployee          `json:"employees"`
		Votes     map[string]map[int64]string `json:"votes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overview); err != nil {
		t.Fatal(err)
	}
	foundInactive := false
	for _, item := range overview.Employees {
		if item.ID == employee.ID && !item.Active {
			foundInactive = true
		}
	}
	if !foundInactive || overview.Votes["2027-03-01"][employee.ID] != "cannot" {
		t.Fatalf("inactive assignee or their vote missing from overview: %s", rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-01","employee_id":0}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove assignment:  %d %s", rec.Code, rec.Body.String())
	}
	assertNoAssignment(t, a, "2027-03-01")
	if _, err := a.store.db.Exec("UPDATE employees SET active = 1 WHERE id = ?", employee.ID); err != nil {
		t.Fatal(err)
	}
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-03","employee_id":`+mustJSON(t, employee.ID)+`}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("assign before reopening: %d %s", rec.Code, rec.Body.String())
	}
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-03", `{"status":"open"}`)
	assertAssignment(t, a, "2027-03-03", employee.ID)
	rec = adminRequest(a, http.MethodPut, "/api/admin/months/2027-03/assignments", `{"day":"2027-03-01","employee_id":`+mustJSON(t, employee.ID)+`}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("assignment while reopened: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodPatch, "/api/admin/months/2027-03", `{"status":"draft"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("backwards lifecycle transition: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCSVExportBOMDisabledDaysAndFormulaProtection(t *testing.T) {
	a := newTestApp(t)
	e := createEmployee(t, a, "=SUM(1,1)")
	adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-04"}`)
	adminRequest(a, http.MethodPut, "/api/admin/months/2027-04/disabled", `{"day":"2027-04-02","disabled":true}`)
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-04", `{"status":"open"}`)
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-04", `{"status":"closed"}`)
	rec := adminRequest(a, http.MethodPut, "/api/admin/months/2027-04/assignments", `{"day":"2027-04-01","employee_id":`+mustJSON(t, e.ID)+`}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("assign before export: %d %s", rec.Code, rec.Body.String())
	}
	rec = adminRequest(a, http.MethodGet, "/api/admin/months/2027-04/export", "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "\ufeff") {
		t.Fatalf("CSV response missing BOM: status=%d body-prefix=%q", rec.Code, rec.Body.String()[:min(20, rec.Body.Len())])
	}
	csvReader := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\ufeff")))
	rows, err := csvReader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 3 || rows[0][1] != "assigned" || rows[0][2] != "'=SUM(1,1)" {
		t.Fatalf("wrong employee columns or assigned column: %v", rows[0])
	}
	seenDisabled := false
	for _, row := range rows[1:] {
		if row[0] == "2027-04-02" {
			seenDisabled = true
			if row[1] != "" || row[2] != "" {
				t.Fatalf("disabled date should be a blank CSV row: %v", row)
			}
		}
		if row[0] == "2027-04-01" {
			if row[1] != "'=SUM(1,1)" || row[2] != "" {
				t.Fatalf("unsafe or incorrect export row: %v", row)
			}
		}
	}
	if !seenDisabled {
		t.Fatal("disabled date missing from CSV")
	}
}

func TestCSVIncludesEnabledDaysWithNoEmployees(t *testing.T) {
	a := newTestApp(t)
	adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-06"}`)
	rec := adminRequest(a, http.MethodGet, "/api/admin/months/2027-06/export", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export empty month: %d %s", rec.Code, rec.Body.String())
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(rec.Body.String(), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 30+1 || len(rows[0]) != 2 || rows[0][0] != "day" || rows[0][1] != "assigned" {
		t.Fatalf("export should include one row per enabled day, even without employees: %v", rows)
	}
}

func TestSoftDelete(t *testing.T) {
	a := newTestApp(t)
	e := createEmployee(t, a, "Ada")
	token := "Bearer " + e.Token
	adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-07"}`)
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-07", `{"status":"open"}`)

	if rec := adminRequest(a, http.MethodPatch, "/api/admin/months/2027-07", `{"deleted":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("delete month: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.request(http.MethodGet, "/api/me", "", token); !strings.Contains(rec.Body.String(), `"months":[]`) {
		t.Fatalf("deleted month visible to voter: %s", rec.Body.String())
	}
	if rec := a.request(http.MethodPut, "/api/vote", `{"day":"2027-07-01","choice":"can"}`, token); rec.Code != http.StatusNotFound {
		t.Fatalf("vote in deleted month: %d", rec.Code)
	}
	if rec := adminRequest(a, http.MethodPatch, "/api/admin/months/2027-07", `{"status":"closed"}`); rec.Code != http.StatusConflict {
		t.Fatalf("status change of deleted month: %d", rec.Code)
	}
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-07", `{"deleted":false}`)
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-07", `{"status":"closed"}`)
	body := `{"day":"2027-07-01","employee_id":` + mustJSON(t, e.ID) + `}`
	if rec := adminRequest(a, http.MethodPut, "/api/admin/months/2027-07/assignments", body); rec.Code != http.StatusNoContent {
		t.Fatalf("assign in restored month: %d %s", rec.Code, rec.Body.String())
	}

	path := "/api/admin/employees/" + mustJSON(t, e.ID)
	if rec := adminRequest(a, http.MethodDelete, path, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete employee: %d %s", rec.Code, rec.Body.String())
	}
	if rec := adminRequest(a, http.MethodGet, "/api/admin/employees", ""); !strings.Contains(rec.Body.String(), `"employees":[]`) {
		t.Fatalf("deleted employee listed: %s", rec.Body.String())
	}
	if rec := a.request(http.MethodGet, "/api/me", "", token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deleted employee link works: %d", rec.Code)
	}
	if rec := adminRequest(a, http.MethodPatch, path, `{"active":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted employee reactivated: %d", rec.Code)
	}
	createEmployee(t, a, "Ada")
	rec := adminRequest(a, http.MethodGet, "/api/admin/months/2027-07/export", "")
	if !strings.Contains(rec.Body.String(), "day,assigned,Ada\n2027-07-01,Ada (deleted #") {
		t.Fatalf("history of deleted employee lost: %s", rec.Body.String())
	}
}

func TestBulkVoteSkipsDisabledDays(t *testing.T) {
	a := newTestApp(t)
	token := "Bearer " + createEmployee(t, a, "Ada").Token
	adminRequest(a, http.MethodPost, "/api/admin/months", `{"month":"2027-02"}`)
	adminRequest(a, http.MethodPut, "/api/admin/months/2027-02/disabled", `{"day":"2027-02-01","disabled":true}`)
	if rec := a.request(http.MethodPut, "/api/vote/bulk", `{"month":"2027-02","choice":"cannot"}`, token); rec.Code != http.StatusConflict {
		t.Fatalf("bulk vote in draft month: %d", rec.Code)
	}
	adminRequest(a, http.MethodPatch, "/api/admin/months/2027-02", `{"status":"open"}`)
	a.request(http.MethodPut, "/api/vote", `{"day":"2027-02-02","choice":"can"}`, token)
	if rec := a.request(http.MethodPut, "/api/vote/bulk", `{"month":"2027-02","choice":"cannot"}`, token); rec.Code != http.StatusNoContent {
		t.Fatalf("bulk vote: %d %s", rec.Code, rec.Body.String())
	}
	var total, cannot int
	if err := a.store.db.QueryRow("SELECT count(*), sum(choice = 'cannot') FROM votes").Scan(&total, &cannot); err != nil {
		t.Fatal(err)
	}
	if total != 27 || cannot != 27 {
		t.Fatalf("votes after bulk = %d, unavailable = %d, want 27", total, cannot)
	}
	if rec := a.request(http.MethodPut, "/api/vote/bulk", `{"month":"2027-02","choice":""}`, token); rec.Code != http.StatusNoContent {
		t.Fatalf("clear month: %d %s", rec.Code, rec.Body.String())
	}
	if err := a.store.db.QueryRow("SELECT count(*) FROM votes").Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Fatalf("votes after clear = %d, want 0", total)
	}
}

func TestHolidaysFile(t *testing.T) {
	data, err := embeddedWeb.ReadFile("web/holidays.json")
	if err != nil {
		t.Fatal(err)
	}
	var years map[string][]string
	if err := json.Unmarshal(data, &years); err != nil {
		t.Fatal(err)
	}
	for year, days := range years {
		for _, day := range days {
			if len(day) < 7 || !strings.HasPrefix(day, year+"-") || !validDay(day, day[:7]) {
				t.Errorf("invalid holiday %q in year %s", day, year)
			}
		}
	}
}

func assertAssignment(t *testing.T, a testApp, day string, want int64) {
	t.Helper()
	var got int64
	if err := a.store.db.QueryRow("SELECT employee_id FROM assignments WHERE month = '2027-03' AND day = ?", day).Scan(&got); err != nil {
		t.Fatalf("load assignment: %v", err)
	}
	if got != want {
		t.Fatalf("assignment for %s = %d, want %d", day, got, want)
	}
}

func assertNoAssignment(t *testing.T, a testApp, day string) {
	t.Helper()
	var count int
	if err := a.store.db.QueryRow("SELECT count(*) FROM assignments WHERE month = '2027-03' AND day = ?", day).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected no assignment for %s, got %d", day, count)
	}
}
