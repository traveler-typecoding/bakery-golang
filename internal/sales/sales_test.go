package sales

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// fakeStore records the last write and query. Customer 1 has sales; customer 2
// has none. Phone "+6281234567890" is taken by customer 1.
type fakeStore struct {
	got       CustomerInput
	gotQuery  CustomerQuery
	writes    int
	customers int // how many customers ListCustomers returns
}

func (f *fakeStore) ListCustomers(_ context.Context, q CustomerQuery) ([]Customer, error) {
	f.gotQuery = q
	list := []Customer{}
	for i := range min(f.customers, q.Limit) {
		list = append(list, Customer{ID: int64(i + 1), Name: "Customer"})
	}
	return list, nil
}

func (f *fakeStore) GetCustomer(_ context.Context, id int64) (Customer, error) {
	if id != 1 && id != 2 {
		return Customer{}, notFound("customer")
	}
	return Customer{ID: id, Name: f.got.Name, Phone: f.got.Phone, Email: f.got.Email,
		BirthDate: f.got.BirthDate, Notes: f.got.Notes}, nil
}

func (f *fakeStore) CreateCustomer(_ context.Context, in CustomerInput) (int64, error) {
	f.writes++
	f.got = in
	if in.Phone == "+6281234567890" {
		return 0, phoneTaken(in.Phone)
	}
	return 2, nil
}

func (f *fakeStore) UpdateCustomer(_ context.Context, id int64, in CustomerInput) error {
	f.writes++
	f.got = in
	if id != 1 && id != 2 {
		return notFound("customer")
	}
	if in.Phone == "+6281234567890" && id != 1 {
		return phoneTaken(in.Phone)
	}
	return nil
}

func (f *fakeStore) DeleteCustomer(_ context.Context, id int64) error {
	f.writes++
	switch id {
	case 1:
		return conflict("the customer has sales, so it can't be deleted")
	case 2:
		return nil
	}
	return notFound("customer")
}

var testNow = time.Date(2026, 5, 10, 9, 0, 0, 0, time.UTC)

func newTestRouter(t *testing.T) (*gin.Engine, *fakeStore, *auth.TokenManager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tokens := auth.NewTokenManager([]byte("test-secret-that-is-at-least-32-bytes!!"), 15*time.Minute)
	store := &fakeStore{customers: 3}
	r := gin.New()
	r.Use(requestid.Middleware())
	svc := &Service{store: store, now: func() time.Time { return testNow }}
	NewHandler(svc).RegisterRoutes(r.Group("", auth.RequireAuth(tokens)))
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

func TestEachCustomerRouteNeedsItsPermission(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	reader, _, _ := tokens.Issue(5, 1, auth.Grants{Permissions: []string{"customers.read"}}, time.Now())
	nobody, _, _ := tokens.Issue(6, 2, auth.Grants{Roles: []string{"staff"}, Permissions: []string{"items.read"}}, time.Now())
	creator, _, _ := tokens.Issue(7, 3, auth.Grants{Permissions: []string{"customers.create"}}, time.Now())
	editor, _, _ := tokens.Issue(8, 4, auth.Grants{Permissions: []string{"customers.update"}}, time.Now())
	deleter, _, _ := tokens.Issue(9, 5, auth.Grants{Permissions: []string{"customers.delete"}}, time.Now())

	tests := []struct {
		name, token, method, path, body string
		want                            int
	}{
		{"reader lists", reader, "GET", "/customers", "", 200},
		{"reader gets", reader, "GET", "/customers/1", "", 200},
		{"reader can't create", reader, "POST", "/customers", `{"name":"Budi"}`, 403},
		{"reader can't update", reader, "PUT", "/customers/1", `{"name":"Budi"}`, 403},
		{"reader can't delete", reader, "DELETE", "/customers/2", "", 403},
		{"other permission can't list", nobody, "GET", "/customers", "", 403},
		{"customers.create creates", creator, "POST", "/customers", `{"name":"Budi"}`, 201},
		{"customers.create can't list", creator, "GET", "/customers", "", 403},
		{"customers.update updates", editor, "PUT", "/customers/1", `{"name":"Budi"}`, 200},
		{"customers.update can't delete", editor, "DELETE", "/customers/2", "", 403},
		{"customers.delete deletes", deleter, "DELETE", "/customers/2", "", 204},
		{"no token", "nope", "GET", "/customers", "", 401},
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

func TestCustomerRules(t *testing.T) {
	r, _, tokens := newTestRouter(t)
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	tests := []struct {
		name, method, path, body string
		want                     int
		wantError                string // substring of the error message
	}{
		{"create", "POST", "/customers", `{"name":"Budi","phone":"0812-3456-7890","email":"budi@example.com","birth_date":"1990-04-01","notes":"Likes rye"}`, 201, ""},
		{"create name only", "POST", "/customers", `{"name":"Siti"}`, 201, ""},
		{"create missing name", "POST", "/customers", `{}`, 400, "name is required"},
		{"create blank name", "POST", "/customers", `{"name":"  "}`, 400, "name is required"},
		{"create long name", "POST", "/customers", `{"name":"` + strings.Repeat("a", 101) + `"}`, 400, "at most 100"},
		{"create taken phone", "POST", "/customers", `{"name":"Ani","phone":"+62 812 3456 7890"}`, 409, "already has phone +6281234567890"},
		{"create phone with letters", "POST", "/customers", `{"name":"Ani","phone":"0812-ABC"}`, 400, "phone"},
		{"create phone too short", "POST", "/customers", `{"name":"Ani","phone":"12345"}`, 400, "6 to 15 digits"},
		{"create phone too long", "POST", "/customers", `{"name":"Ani","phone":"1234567890123456"}`, 400, "6 to 15 digits"},
		{"create plus inside phone", "POST", "/customers", `{"name":"Ani","phone":"0812+3456"}`, 400, "phone"},
		{"create bad email", "POST", "/customers", `{"name":"Ani","email":"not an email"}`, 400, "email"},
		{"create named email", "POST", "/customers", `{"name":"Ani","email":"Ani <ani@example.com>"}`, 400, "email"},
		{"create bad birth date", "POST", "/customers", `{"name":"Ani","birth_date":"01-04-1990"}`, 400, "YYYY-MM-DD"},
		{"create future birth date", "POST", "/customers", `{"name":"Ani","birth_date":"2026-05-11"}`, 400, "between 1900-01-01 and today"},
		{"create birth date today", "POST", "/customers", `{"name":"Ani","birth_date":"2026-05-10"}`, 201, ""},
		{"create birth date before 1900", "POST", "/customers", `{"name":"Ani","birth_date":"1899-12-31"}`, 400, "between"},
		{"create long notes", "POST", "/customers", `{"name":"Ani","notes":"` + strings.Repeat("n", 1001) + `"}`, 400, "notes"},
		{"update", "PUT", "/customers/1", `{"name":"Budi S","phone":"+6281234567890"}`, 200, ""},
		{"update other with taken phone", "PUT", "/customers/2", `{"name":"Ani","phone":"+6281234567890"}`, 409, "already has phone"},
		{"update missing", "PUT", "/customers/99", `{"name":"X"}`, 404, "customer not found"},
		{"update without name", "PUT", "/customers/1", `{"phone":"0812"}`, 400, "name is required"},
		{"get missing", "GET", "/customers/99", ``, 404, "customer not found"},
		{"bad id", "GET", "/customers/abc", ``, 400, "positive number"},
		{"delete with sales", "DELETE", "/customers/1", ``, 409, "has sales"},
		{"delete", "DELETE", "/customers/2", ``, 204, ""},
		{"delete missing", "DELETE", "/customers/99", ``, 404, "customer not found"},
		{"list bad limit", "GET", "/customers?limit=abc", ``, 400, "limit must be a number"},
		{"list limit too big", "GET", "/customers?limit=201", ``, 400, "limit must be 1 to 200"},
		{"list limit negative", "GET", "/customers?limit=-1", ``, 400, "limit must be 1 to 200"},
		{"list long search", "GET", "/customers?q=" + strings.Repeat("a", 101), ``, 400, "search"},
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

func TestCustomerWritesCleanInput(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	root, _, _ := tokens.Issue(1, 2, auth.Grants{Roles: []string{auth.RoleSuperAdmin}}, time.Now())

	// Text is trimmed; phone separators are removed.
	w := call(r, root, "POST", "/customers", `{"name":" Budi ","phone":" (0812) 3456-78.90 ","email":" budi@example.com ","birth_date":" 1990-04-01 ","notes":"  Likes rye  ","loyalty_points":500}`)
	if w.Code != 201 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	want := CustomerInput{Name: "Budi", Phone: "081234567890", Email: "budi@example.com", BirthDate: "1990-04-01", Notes: "Likes rye"}
	if store.got != want {
		t.Errorf("customer = %+v, want %+v", store.got, want)
	}
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body["phone"] != "081234567890" || body["request_id"] == "" || body["id"] != float64(2) {
		t.Errorf("response = %s", w.Body)
	}
	// loyalty_points in the body is ignored, not written.
	if body["loyalty_points"] != float64(0) {
		t.Errorf("loyalty_points = %v, want 0", body["loyalty_points"])
	}

	// PUT replaces every field: missing optional fields are cleared.
	w = call(r, root, "PUT", "/customers/2", `{"name":"Budi"}`)
	if w.Code != 200 || store.got != (CustomerInput{Name: "Budi"}) {
		t.Errorf("update: status %d, customer %+v", w.Code, store.got)
	}
}

func TestListCustomers(t *testing.T) {
	r, store, tokens := newTestRouter(t)
	reader, _, _ := tokens.Issue(5, 1, auth.Grants{Permissions: []string{"customers.read"}}, time.Now())

	list := func(path string) (customers []Customer, hasMore bool) {
		t.Helper()
		w := call(r, reader, "GET", path, "")
		if w.Code != 200 {
			t.Fatalf("GET %s: status %d: %s", path, w.Code, w.Body)
		}
		var body struct {
			Customers []Customer `json:"customers"`
			HasMore   *bool      `json:"has_more"`
			RequestID string     `json:"request_id"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body.Customers == nil || body.HasMore == nil || body.RequestID == "" {
			t.Fatalf("GET %s: body = %s, want customers, has_more and request_id", path, w.Body)
		}
		return body.Customers, *body.HasMore
	}

	// Default limit 50; the store is asked for one more to know about the rest.
	got, more := list("/customers")
	if len(got) != 3 || more || store.gotQuery != (CustomerQuery{Limit: 51}) {
		t.Errorf("default: %d customers, more %v, query %+v", len(got), more, store.gotQuery)
	}

	// 3 customers, limit 2: two shown, more.
	got, more = list("/customers?limit=2")
	if len(got) != 2 || !more {
		t.Errorf("limit 2: %d customers, more %v", len(got), more)
	}

	// Exactly the limit: no more.
	if got, more = list("/customers?limit=3"); len(got) != 3 || more {
		t.Errorf("limit 3: %d customers, more %v", len(got), more)
	}

	// The search is trimmed; its digits are used for the phone match.
	list("/customers?q=%20%2B62%20812-34%20")
	if want := (CustomerQuery{Search: "+62 812-34", PhoneDigits: "6281234", Limit: 51}); store.gotQuery != want {
		t.Errorf("query = %+v, want %+v", store.gotQuery, want)
	}
	// A search with letters or other signs isn't matched against phones.
	for _, q := range []string{"Budi", "Budi 2", "i_1", "+", "0812+34"} {
		list("/customers?q=" + url.QueryEscape(q))
		if want := (CustomerQuery{Search: q, Limit: 51}); store.gotQuery != want {
			t.Errorf("q %q: query = %+v, want %+v", q, store.gotQuery, want)
		}
	}
	list("/customers?q=" + url.QueryEscape("(0812) 34.5"))
	if store.gotQuery.PhoneDigits != "0812345" {
		t.Errorf("phone digits = %q, want 0812345", store.gotQuery.PhoneDigits)
	}
}
