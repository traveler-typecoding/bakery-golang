package access

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// fakeStore records the last write; reads return fixed data.
// Role 1 is super_admin, role 2 is staff. User 7 exists.
type fakeStore struct {
	gotCodes      []string
	gotOverrides  []Override
	gotActor      int64
	gotNewUser    NewUser
	gotUpdate     UserUpdate
	gotHash       string
	gotAssignment NewAssignment
	gotEndID      int64
	gotEndTo      time.Time
	writes        int
}

func (f *fakeStore) ListPermissions(context.Context) ([]Permission, error) {
	return []Permission{}, nil
}
func (f *fakeStore) ListRoles(context.Context) ([]Role, error) { return []Role{}, nil }

func (f *fakeStore) GetRole(_ context.Context, id int64) (Role, error) {
	switch id {
	case 1:
		return Role{ID: 1, Code: auth.RoleSuperAdmin, BuiltIn: true}, nil
	case 2:
		return Role{ID: 2, Code: "staff", Name: "Staff", Permissions: f.gotCodes}, nil
	}
	return Role{}, notFound("role")
}

func (f *fakeStore) CreateRole(_ context.Context, code, _ string) (int64, error) {
	f.writes++
	if code == "staff" {
		return 0, conflict("a role with code %q already exists", code)
	}
	return 2, nil
}

func (f *fakeStore) RenameRole(context.Context, int64, string) error { f.writes++; return nil }

func (f *fakeStore) ReplaceRolePermissions(_ context.Context, _ int64, codes []string, actor int64) error {
	f.writes++
	f.gotCodes, f.gotActor = codes, actor
	return nil
}

func (f *fakeStore) DeleteRole(context.Context, int64) error { f.writes++; return nil }

func (f *fakeStore) ListUsers(context.Context) ([]UserSummary, error) { return []UserSummary{}, nil }

func (f *fakeStore) GetUser(_ context.Context, id int64) (UserSummary, error) {
	if id != 7 {
		return UserSummary{}, notFound("user")
	}
	return UserSummary{ID: 7, Username: "lucky", Roles: []string{"staff"}}, nil
}

func (f *fakeStore) ListOverrides(context.Context, int64) ([]Override, error) {
	return f.gotOverrides, nil
}

func (f *fakeStore) ListAssignments(context.Context, int64) ([]Assignment, error) {
	if f.gotNewUser.OutletID == 0 {
		return []Assignment{}, nil
	}
	return []Assignment{{OutletID: f.gotNewUser.OutletID, PositionID: f.gotNewUser.PositionID, IsPrimary: true}}, nil
}

func (f *fakeStore) ListJobHistory(context.Context, int64) ([]Assignment, error) {
	ended := "2026-02-01"
	return []Assignment{{ID: 9, OutletID: 3, PositionID: 2, ValidFrom: "2026-01-05", ValidTo: &ended}}, nil
}

func (f *fakeStore) AddAssignment(_ context.Context, userID int64, a NewAssignment, actor int64) error {
	f.writes++
	f.gotAssignment, f.gotActor = a, actor
	if userID != 7 {
		return notFound("user")
	}
	return nil
}

func (f *fakeStore) EndAssignment(_ context.Context, userID, assignmentID int64, to time.Time) error {
	f.writes++
	f.gotEndID, f.gotEndTo = assignmentID, to
	if userID != 7 || assignmentID != 11 {
		return notFound("job")
	}
	return nil
}

func (f *fakeStore) CreateUser(_ context.Context, u NewUser, actor int64) (int64, error) {
	f.writes++
	f.gotNewUser, f.gotActor = u, actor
	if u.Username == "taken" {
		return 0, conflict("username %q is already taken", u.Username)
	}
	return 7, nil
}

func (f *fakeStore) UpdateUser(_ context.Context, id int64, u UserUpdate) error {
	f.writes++
	f.gotUpdate = u
	if id != 7 {
		return notFound("user")
	}
	return nil
}

func (f *fakeStore) SetPassword(_ context.Context, id int64, hash string) error {
	f.writes++
	f.gotHash = hash
	if id != 7 {
		return notFound("user")
	}
	return nil
}

func (f *fakeStore) ReplaceUserRoles(_ context.Context, userID int64, codes []string, actor int64) error {
	f.writes++
	f.gotCodes, f.gotActor = codes, actor
	if userID != 7 {
		return notFound("user")
	}
	return nil
}

func (f *fakeStore) ReplaceUserOverrides(_ context.Context, _ int64, o []Override, actor int64) error {
	f.writes++
	f.gotOverrides, f.gotActor = o, actor
	return nil
}

type fakeEffective struct{}

func (fakeEffective) PermissionCodes(context.Context, int64) ([]string, error) {
	return []string{"outlets.read"}, nil
}

func newTestRouter(t *testing.T) (*gin.Engine, *fakeStore, *auth.TokenManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tokens := auth.NewTokenManager([]byte("test-secret-that-is-at-least-32-bytes!!"), 15*time.Minute)
	store := &fakeStore{}
	r := gin.New()
	r.Use(requestid.Middleware())
	admin := r.Group("/admin", auth.RequireAuth(tokens), auth.RequireSuperAdmin())
	NewHandler(&Service{
		store:     store,
		effective: fakeEffective{},
		hash:      func(p string) (string, error) { return "hash:" + p, nil }, // bcrypt is slow
		now:       func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) },
	}).RegisterRoutes(admin)
	return r, store, tokens
}

func call(r *gin.Engine, token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAdminRequiresSuperAdmin(t *testing.T) {
	r, _, tokens := newTestRouter(t)
	manager, _, _ := tokens.Issue(5, 1, auth.Grants{Roles: []string{"manager"}, Permissions: []string{"outlets.create"}}, time.Now())
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	if w := call(r, manager, http.MethodGet, "/admin/roles", ""); w.Code != http.StatusForbidden {
		t.Errorf("manager: status %d, want 403", w.Code)
	}
	if w := call(r, "nope", http.MethodGet, "/admin/roles", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("bad token: status %d, want 401", w.Code)
	}
	w := call(r, root, http.MethodGet, "/admin/roles", "")
	if w.Code != http.StatusOK {
		t.Fatalf("super admin: status %d, want 200 (%s)", w.Code, w.Body)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if _, ok := body["roles"]; !ok || body["request_id"] == "" {
		t.Errorf("body = %s, want roles and request_id", w.Body)
	}
}

func TestAdminRules(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	tests := []struct {
		name, method, path, body string
		want                     int
		wantError                string // substring of the error message
	}{
		{"create role", "POST", "/admin/roles", `{"code":"cashier","name":" Cashier "}`, 201, ""},
		{"create duplicate code", "POST", "/admin/roles", `{"code":"staff","name":"Staff"}`, 409, "already exists"},
		{"create reserved code", "POST", "/admin/roles", `{"code":"super_admin","name":"X"}`, 400, "reserved"},
		{"create bad code", "POST", "/admin/roles", `{"code":"Store Staff","name":"X"}`, 400, "lowercase"},
		{"create blank name", "POST", "/admin/roles", `{"code":"baker","name":"   "}`, 400, "name is required"},
		{"create missing fields", "POST", "/admin/roles", `{}`, 400, "required"},
		{"rename", "PUT", "/admin/roles/2", `{"name":"Store Staff"}`, 200, ""},
		{"rename super_admin", "PUT", "/admin/roles/1", `{"name":"Root"}`, 409, "can't be changed"},
		{"rename missing role", "PUT", "/admin/roles/99", `{"name":"X"}`, 404, "role not found"},
		{"bad id", "GET", "/admin/roles/abc", ``, 400, "positive number"},
		{"permissions field missing", "PUT", "/admin/roles/2/permissions", `{}`, 400, "use []"},
		{"permissions null", "PUT", "/admin/roles/2/permissions", `{"permissions":null}`, 400, "use []"},
		{"permissions empty list", "PUT", "/admin/roles/2/permissions", `{"permissions":[]}`, 200, ""},
		{"super_admin permissions", "PUT", "/admin/roles/1/permissions", `{"permissions":["outlets.read"]}`, 409, "can't be changed"},
		{"delete super_admin", "DELETE", "/admin/roles/1", ``, 409, "can't be changed"},
		{"delete role", "DELETE", "/admin/roles/2", ``, 204, ""},
		{"give super_admin", "PUT", "/admin/users/7/roles", `{"roles":["staff","super_admin"]}`, 400, "cmd/seed"},
		{"roles of missing user", "PUT", "/admin/users/99/roles", `{"roles":[]}`, 404, "user not found"},
		{"bad effect", "PUT", "/admin/users/7/permissions", `{"overrides":[{"permission":"outlets.create","effect":"maybe"}]}`, 400, "effect"},
		{"allow and deny", "PUT", "/admin/users/7/permissions", `{"overrides":[{"permission":"outlets.create","effect":"allow"},{"permission":"outlets.create","effect":"deny"}]}`, 400, "both allowed and denied"},
		{"missing user", "GET", "/admin/users/99", ``, 404, "user not found"},
		{"create user", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","roles":["staff"]}`, 201, ""},
		{"create user missing fields", "POST", "/admin/users", `{"username":"lucky"}`, 400, "required"},
		{"create user bad username", "POST", "/admin/users", `{"username":"Lucky W","password":"luckypass1","full_name":"Lucky","employee_no":"E2"}`, 400, "lowercase"},
		{"create user short password", "POST", "/admin/users", `{"username":"lucky","password":"short","full_name":"Lucky","employee_no":"E2"}`, 400, "at least 8"},
		{"create user bad date", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","hire_date":"05/01/2026"}`, 400, "YYYY-MM-DD"},
		{"create user as super_admin", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","roles":["super_admin"]}`, 400, "cmd/seed"},
		{"create user taken", "POST", "/admin/users", `{"username":"taken","password":"luckypass1","full_name":"Lucky","employee_no":"E2"}`, 409, "already taken"},
		{"create user with job", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","outlet_id":3,"position_id":4}`, 201, ""},
		{"create user null job", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","outlet_id":null,"position_id":null}`, 201, ""},
		{"create user outlet only", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","outlet_id":3}`, 400, "both an outlet and a position"},
		{"create user position only", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","position_id":4}`, 400, "both an outlet and a position"},
		{"create user negative job", "POST", "/admin/users", `{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","outlet_id":-1,"position_id":4}`, 400, "positive"},
		{"update user", "PUT", "/admin/users/7", `{"username":"lucky","full_name":"Lucky W","login_active":false}`, 200, ""},
		{"update user without login_active", "PUT", "/admin/users/7", `{"username":"lucky","full_name":"Lucky"}`, 400, "required"},
		{"deactivate yourself", "PUT", "/admin/users/1", `{"username":"owner","full_name":"Owner","login_active":false}`, 400, "your own login"},
		{"update missing user", "PUT", "/admin/users/99", `{"username":"x_y","full_name":"X","login_active":true}`, 404, "user not found"},
		{"set password", "PUT", "/admin/users/7/password", `{"password":"newpass123"}`, 204, ""},
		{"set short password", "PUT", "/admin/users/7/password", `{"password":"short"}`, 400, "at least 8"},
		{"add job", "POST", "/admin/users/7/assignments", `{"outlet_id":3,"position_id":4,"valid_from":"2026-07-01","is_primary":true,"change_reason":"promotion"}`, 201, ""},
		{"add job without is_primary", "POST", "/admin/users/7/assignments", `{"outlet_id":3,"position_id":4,"change_reason":"promotion"}`, 400, "required"},
		{"add job without outlet", "POST", "/admin/users/7/assignments", `{"position_id":4,"is_primary":false,"change_reason":"additional"}`, 400, "required"},
		{"add job negative outlet", "POST", "/admin/users/7/assignments", `{"outlet_id":-3,"position_id":4,"is_primary":false,"change_reason":"additional"}`, 400, "positive"},
		{"add job bad reason", "POST", "/admin/users/7/assignments", `{"outlet_id":3,"position_id":4,"is_primary":false,"change_reason":"fired"}`, 400, "change_reason must be one of"},
		{"add job bad date", "POST", "/admin/users/7/assignments", `{"outlet_id":3,"position_id":4,"valid_from":"01/07/2026","is_primary":false,"change_reason":"additional"}`, 400, "YYYY-MM-DD"},
		{"add job long note", "POST", "/admin/users/7/assignments", `{"outlet_id":3,"position_id":4,"is_primary":false,"change_reason":"other","note":"` + strings.Repeat("n", 501) + `"}`, 400, "note"},
		{"add job missing user", "POST", "/admin/users/99/assignments", `{"outlet_id":3,"position_id":4,"is_primary":true,"change_reason":"hire"}`, 404, "user not found"},
		{"end job", "PUT", "/admin/users/7/assignments/11/end", `{"valid_to":"2026-08-01"}`, 200, ""},
		{"end job without date", "PUT", "/admin/users/7/assignments/11/end", `{}`, 400, "valid_to is required"},
		{"end job bad date", "PUT", "/admin/users/7/assignments/11/end", `{"valid_to":"tomorrow"}`, 400, "YYYY-MM-DD"},
		{"end job bad id", "PUT", "/admin/users/7/assignments/x/end", `{"valid_to":"2026-08-01"}`, 400, "positive number"},
		{"end someone else's job", "PUT", "/admin/users/7/assignments/12/end", `{"valid_to":"2026-08-01"}`, 404, "job not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := call(r, root, tt.method, tt.path, tt.body)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body)
			}
			if tt.wantError == "" {
				return
			}
			var body struct{ Error, RequestID string }
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if !strings.Contains(body.Error, tt.wantError) {
				t.Errorf("error = %q, want it to contain %q", body.Error, tt.wantError)
			}
		})
	}

	// Nothing was written for super_admin requests that were refused.
	before := store.writes
	call(r, root, "PUT", "/admin/users/7/roles", `{"roles":["super_admin"]}`)
	call(r, root, "DELETE", "/admin/roles/1", ``)
	if store.writes != before {
		t.Errorf("refused requests wrote %d times", store.writes-before)
	}
}

func TestAdminWritesCleanInput(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	w := call(r, root, "PUT", "/admin/roles/2/permissions",
		`{"permissions":[" outlets.read","outlets.read","employees.read"]}`)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if want := []string{"outlets.read", "employees.read"}; !slices.Equal(store.gotCodes, want) {
		t.Errorf("codes = %v, want %v (trimmed, no duplicates)", store.gotCodes, want)
	}
	if store.gotActor != 1 {
		t.Errorf("granted_by = %d, want 1 (the caller)", store.gotActor)
	}

	w = call(r, root, "PUT", "/admin/users/7/permissions",
		`{"overrides":[{"permission":"outlets.create","effect":"allow"},{"permission":"outlets.create","effect":"allow"}]}`)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if len(store.gotOverrides) != 1 {
		t.Errorf("overrides = %v, want the duplicate dropped", store.gotOverrides)
	}
	var ua UserAccess
	_ = json.Unmarshal(w.Body.Bytes(), &ua)
	if ua.Username != "lucky" || ua.IsSuperAdmin || !slices.Equal(ua.Permissions, []string{"outlets.read"}) || len(ua.Overrides) != 1 {
		t.Errorf("response = %+v", ua)
	}

	// New user: trimmed fields, hashed password, today's hire date by default.
	w = call(r, root, "POST", "/admin/users",
		`{"username":" lucky ","password":"luckypass1","full_name":" Lucky ","employee_no":" E2 ","roles":["staff","staff"]}`)
	if w.Code != 201 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	u := store.gotNewUser
	if u.Username != "lucky" || u.FullName != "Lucky" || u.EmployeeNo != "E2" ||
		u.PasswordHash != "hash:luckypass1" || u.HireDate.Format(time.DateOnly) != "2026-03-01" ||
		!slices.Equal(u.Roles, []string{"staff"}) {
		t.Errorf("new user = %+v", u)
	}
	if strings.Contains(w.Body.String(), "luckypass1") {
		t.Error("response contains the password")
	}
	if u.OutletID != 0 || u.PositionID != 0 {
		t.Errorf("job = outlet %d, position %d, want none", u.OutletID, u.PositionID)
	}

	// New user with a first job: the ids reach the store and the response.
	w = call(r, root, "POST", "/admin/users",
		`{"username":"lucky","password":"luckypass1","full_name":"Lucky","employee_no":"E2","outlet_id":3,"position_id":4}`)
	if w.Code != 201 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if u := store.gotNewUser; u.OutletID != 3 || u.PositionID != 4 {
		t.Errorf("job = outlet %d, position %d, want 3 and 4", u.OutletID, u.PositionID)
	}
	ua = UserAccess{}
	_ = json.Unmarshal(w.Body.Bytes(), &ua)
	if len(ua.Assignments) != 1 || ua.Assignments[0].OutletID != 3 || !ua.Assignments[0].IsPrimary {
		t.Errorf("assignments = %+v", ua.Assignments)
	}
	if len(ua.JobHistory) != 1 || ua.JobHistory[0].ID != 9 || *ua.JobHistory[0].ValidTo != "2026-02-01" {
		t.Errorf("job_history = %+v", ua.JobHistory)
	}

	call(r, root, "PUT", "/admin/users/7/password", `{"password":"newpass123"}`)
	if store.gotHash != "hash:newpass123" {
		t.Errorf("stored hash = %q", store.gotHash)
	}

	// New job: start date defaults to today, text is trimmed, caller is created_by.
	w = call(r, root, "POST", "/admin/users/7/assignments",
		`{"outlet_id":3,"position_id":4,"is_primary":false,"change_reason":" additional ","note":"  weekend shifts "}`)
	if w.Code != 201 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	want := NewAssignment{OutletID: 3, PositionID: 4, ValidFrom: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		ChangeReason: "additional", Note: "weekend shifts"}
	if store.gotAssignment != want || store.gotActor != 1 {
		t.Errorf("assignment = %+v by %d, want %+v by 1", store.gotAssignment, store.gotActor, want)
	}

	call(r, root, "PUT", "/admin/users/7/assignments/11/end", `{"valid_to":" 2026-08-01 "}`)
	if store.gotEndID != 11 || store.gotEndTo.Format(time.DateOnly) != "2026-08-01" {
		t.Errorf("end = job %d on %s", store.gotEndID, store.gotEndTo)
	}
}
