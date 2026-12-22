package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/apierror"
	"bakery-golang/internal/requestid"
)

func TestRequireAuthAndRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tokens := NewTokenManager(testSecret, 15*time.Minute)

	r := gin.New()
	r.Use(requestid.Middleware())
	r.GET("/me", RequireAuth(tokens), func(c *gin.Context) {
		id, _ := CurrentIdentity(c)
		c.JSON(http.StatusOK, gin.H{"user_id": id.UserID})
	})
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }
	r.GET("/manager-only", RequireAuth(tokens), RequireRole("manager", "owner"), ok)
	r.POST("/outlets", RequireAuth(tokens), RequirePermission("outlets", ActionCreate), ok)
	r.GET("/permissions", RequireAuth(tokens), RequireSuperAdmin(), ok)

	cashier, _, _ := tokens.Issue(5, 1, Grants{Roles: []string{"cashier"}, Permissions: []string{"outlets.read"}}, time.Now())
	manager, _, _ := tokens.Issue(6, 2, Grants{Roles: []string{"manager"}, Permissions: []string{"outlets.create"}}, time.Now())
	root, _, _ := tokens.Issue(1, 3, Grants{Roles: []string{RoleSuperAdmin}}, time.Now())

	tests := []struct {
		name   string
		method string
		path   string
		header string
		want   int
	}{
		{"no header", http.MethodGet, "/me", "", http.StatusUnauthorized},
		{"wrong scheme", http.MethodGet, "/me", "Basic " + cashier, http.StatusUnauthorized},
		{"garbage token", http.MethodGet, "/me", "Bearer nope", http.StatusUnauthorized},
		{"valid token", http.MethodGet, "/me", "Bearer " + cashier, http.StatusOK},
		{"lowercase bearer", http.MethodGet, "/me", "bearer " + cashier, http.StatusOK},
		{"missing role", http.MethodGet, "/manager-only", "Bearer " + cashier, http.StatusForbidden},
		{"has role", http.MethodGet, "/manager-only", "Bearer " + manager, http.StatusOK},
		{"super admin passes role check", http.MethodGet, "/manager-only", "Bearer " + root, http.StatusOK},
		{"missing permission", http.MethodPost, "/outlets", "Bearer " + cashier, http.StatusForbidden},
		{"has permission", http.MethodPost, "/outlets", "Bearer " + manager, http.StatusOK},
		{"super admin passes permission check", http.MethodPost, "/outlets", "Bearer " + root, http.StatusOK},
		{"permission page needs super admin", http.MethodGet, "/permissions", "Bearer " + manager, http.StatusForbidden},
		{"super admin manages permissions", http.MethodGet, "/permissions", "Bearer " + root, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body.String())
			}
			if w.Code == http.StatusOK {
				return
			}
			var body apierror.Response
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q: %v", w.Body.String(), err)
			}
			if id := w.Header().Get(requestid.Header); body.Error == "" || id == "" || body.RequestID != id {
				t.Errorf("body = %+v, header id = %q; want error and matching request_id", body, id)
			}
		})
	}
}
