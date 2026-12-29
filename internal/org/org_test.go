package org

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// fakeStore records the last write. Outlet 1 and position 1 exist and are
// used by employees; code "JKT-01" / "baker" are taken.
type fakeStore struct {
	gotOutlet   OutletInput
	gotPosition PositionInput
	writes      int
}

func (f *fakeStore) ListOutlets(context.Context) ([]Outlet, error) {
	return []Outlet{{ID: 1, Code: "JKT-01", Name: "Jakarta", IsActive: true}}, nil
}

func (f *fakeStore) GetOutlet(_ context.Context, id int64) (Outlet, error) {
	if id != 1 && id != 2 {
		return Outlet{}, notFound("outlet")
	}
	return Outlet{ID: id, Code: f.gotOutlet.Code, Name: f.gotOutlet.Name, Address: f.gotOutlet.Address, IsActive: f.gotOutlet.IsActive}, nil
}

func (f *fakeStore) CreateOutlet(_ context.Context, in OutletInput) (int64, error) {
	f.writes++
	f.gotOutlet = in
	if in.Code == "JKT-01" {
		return 0, conflict("an outlet with code %q already exists", in.Code)
	}
	return 2, nil
}

func (f *fakeStore) UpdateOutlet(_ context.Context, id int64, in OutletInput) error {
	f.writes++
	f.gotOutlet = in
	if id != 1 && id != 2 {
		return notFound("outlet")
	}
	return nil
}

func (f *fakeStore) DeleteOutlet(_ context.Context, id int64) error {
	f.writes++
	switch id {
	case 1:
		return conflict("the outlet is still used by employees or other records; make it inactive instead")
	case 2:
		return nil
	}
	return notFound("outlet")
}

func (f *fakeStore) ListPositions(context.Context) ([]Position, error) {
	return []Position{{ID: 1, Code: "baker", Name: "Baker", IsActive: true}}, nil
}

func (f *fakeStore) GetPosition(_ context.Context, id int64) (Position, error) {
	if id != 1 && id != 2 {
		return Position{}, notFound("position")
	}
	return Position{ID: id, Code: f.gotPosition.Code, Name: f.gotPosition.Name, IsActive: f.gotPosition.IsActive}, nil
}

func (f *fakeStore) CreatePosition(_ context.Context, in PositionInput) (int64, error) {
	f.writes++
	f.gotPosition = in
	if in.Code == "baker" {
		return 0, conflict("a position with code %q already exists", in.Code)
	}
	return 2, nil
}

func (f *fakeStore) UpdatePosition(_ context.Context, id int64, in PositionInput) error {
	f.writes++
	f.gotPosition = in
	if id != 1 && id != 2 {
		return notFound("position")
	}
	return nil
}

func (f *fakeStore) DeletePosition(_ context.Context, id int64) error {
	f.writes++
	switch id {
	case 1:
		return conflict("the position is still used by employees; make it inactive instead")
	case 2:
		return nil
	}
	return notFound("position")
}

func newTestRouter(t *testing.T) (*gin.Engine, *fakeStore, *auth.TokenManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tokens := auth.NewTokenManager([]byte("test-secret-that-is-at-least-32-bytes!!"), 15*time.Minute)
	store := &fakeStore{}
	r := gin.New()
	r.Use(requestid.Middleware())
	NewHandler(&Service{store: store}).RegisterRoutes(r.Group("", auth.RequireAuth(tokens)))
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

func TestEachRouteNeedsItsPermission(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	reader, _, _ := tokens.Issue(5, 1, auth.Grants{Roles: []string{"staff"}, Permissions: []string{"outlets.read", "positions.read"}}, time.Now())
	nobody, _, _ := tokens.Issue(6, 2, auth.Grants{Roles: []string{"staff"}}, time.Now())
	editor, _, _ := tokens.Issue(7, 3, auth.Grants{Permissions: []string{"outlets.update"}}, time.Now())

	tests := []struct {
		name, token, method, path, body string
		want                            int
	}{
		{"reader lists outlets", reader, "GET", "/outlets", "", 200},
		{"reader gets outlet", reader, "GET", "/outlets/1", "", 200},
		{"reader lists positions", reader, "GET", "/positions", "", 200},
		{"reader can't create outlet", reader, "POST", "/outlets", `{"code":"BDG","name":"Bandung"}`, 403},
		{"reader can't update outlet", reader, "PUT", "/outlets/1", `{"code":"JKT-01","name":"J","is_active":true}`, 403},
		{"reader can't delete outlet", reader, "DELETE", "/outlets/2", "", 403},
		{"reader can't create position", reader, "POST", "/positions", `{"code":"cashier","name":"Cashier"}`, 403},
		{"reader can't delete position", reader, "DELETE", "/positions/2", "", 403},
		{"no permission can't list outlets", nobody, "GET", "/outlets", "", 403},
		{"no permission can't list positions", nobody, "GET", "/positions", "", 403},
		{"outlets.update can update outlet", editor, "PUT", "/outlets/1", `{"code":"JKT-01","name":"J","is_active":true}`, 200},
		{"outlets.update can't update position", editor, "PUT", "/positions/1", `{"code":"baker","name":"B","is_active":true}`, 403},
		{"no token", "nope", "GET", "/outlets", "", 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := store.writes
			w := call(r, tt.token, tt.method, tt.path, tt.body)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body)
			}
			if tt.want >= 400 && store.writes != before {
				t.Error("a refused request wrote to the store")
			}
		})
	}
}

func TestOrgRules(t *testing.T) {
	r, _, tokens := newTestRouter(t)
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	tests := []struct {
		name, method, path, body string
		want                     int
		wantError                string // substring of the error message
	}{
		{"create outlet", "POST", "/outlets", `{"code":"bdg-01","name":"Bandung","address":"Jl. Braga 1"}`, 201, ""},
		{"create outlet duplicate", "POST", "/outlets", `{"code":"jkt-01","name":"Jakarta"}`, 409, "already exists"},
		{"create outlet bad code", "POST", "/outlets", `{"code":"Main Street","name":"X"}`, 400, "letters, digits"},
		{"create outlet short code", "POST", "/outlets", `{"code":"A","name":"X"}`, 400, "2 to 20"},
		{"create outlet blank name", "POST", "/outlets", `{"code":"BDG","name":"  "}`, 400, "name is required"},
		{"create outlet missing fields", "POST", "/outlets", `{}`, 400, "required"},
		{"create outlet long address", "POST", "/outlets", `{"code":"BDG","name":"B","address":"` + strings.Repeat("a", 501) + `"}`, 400, "address"},
		{"update outlet", "PUT", "/outlets/1", `{"code":"JKT-01","name":"Jakarta","address":"","is_active":false}`, 200, ""},
		{"update outlet without is_active", "PUT", "/outlets/1", `{"code":"JKT-01","name":"Jakarta"}`, 400, "is_active"},
		{"update missing outlet", "PUT", "/outlets/99", `{"code":"X1","name":"X","is_active":true}`, 404, "outlet not found"},
		{"get missing outlet", "GET", "/outlets/99", ``, 404, "outlet not found"},
		{"bad outlet id", "GET", "/outlets/abc", ``, 400, "positive number"},
		{"delete used outlet", "DELETE", "/outlets/1", ``, 409, "inactive instead"},
		{"delete outlet", "DELETE", "/outlets/2", ``, 204, ""},
		{"delete missing outlet", "DELETE", "/outlets/99", ``, 404, "outlet not found"},

		{"create position", "POST", "/positions", `{"code":"store_manager","name":"Store Manager"}`, 201, ""},
		{"create position duplicate", "POST", "/positions", `{"code":"baker","name":"Baker"}`, 409, "already exists"},
		{"create position bad code", "POST", "/positions", `{"code":"Store Manager","name":"X"}`, 400, "lowercase"},
		{"update position", "PUT", "/positions/1", `{"code":"baker","name":"Head Baker","is_active":true}`, 200, ""},
		{"update position without is_active", "PUT", "/positions/1", `{"code":"baker","name":"Baker"}`, 400, "is_active"},
		{"update missing position", "PUT", "/positions/99", `{"code":"x_y","name":"X","is_active":true}`, 404, "position not found"},
		{"delete used position", "DELETE", "/positions/1", ``, 409, "inactive instead"},
		{"delete position", "DELETE", "/positions/2", ``, 204, ""},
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
			var body struct {
				Error     string `json:"error"`
				RequestID string `json:"request_id"`
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if !strings.Contains(body.Error, tt.wantError) || body.RequestID == "" {
				t.Errorf("body = %s, want error containing %q and a request_id", w.Body, tt.wantError)
			}
		})
	}
}

func TestOrgWritesCleanInput(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	// New outlets are active; code is upper-cased, text trimmed.
	w := call(r, root, "POST", "/outlets", `{"code":" bdg-01 ","name":" Bandung ","address":"  Jl. Braga 1 "}`)
	if w.Code != 201 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if got, want := store.gotOutlet, (OutletInput{Code: "BDG-01", Name: "Bandung", Address: "Jl. Braga 1", IsActive: true}); got != want {
		t.Errorf("outlet = %+v, want %+v", got, want)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["code"] != "BDG-01" || body["request_id"] == "" || body["id"] != float64(2) {
		t.Errorf("response = %s", w.Body)
	}

	w = call(r, root, "PUT", "/outlets/2", `{"code":"BDG-01","name":"Bandung","is_active":false}`)
	if w.Code != 200 || store.gotOutlet.IsActive || store.gotOutlet.Address != "" {
		t.Errorf("update: status %d, outlet %+v", w.Code, store.gotOutlet)
	}

	w = call(r, root, "POST", "/positions", `{"code":" cashier ","name":" Cashier "}`)
	if w.Code != 201 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if got, want := store.gotPosition, (PositionInput{Code: "cashier", Name: "Cashier", IsActive: true}); got != want {
		t.Errorf("position = %+v, want %+v", got, want)
	}

	w = call(r, root, "GET", "/outlets", "")
	body = nil
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if _, ok := body["outlets"]; !ok || body["request_id"] == "" {
		t.Errorf("list body = %s, want outlets and request_id", w.Body)
	}
}
