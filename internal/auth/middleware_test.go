package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestRequireAuthAndRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tokens := NewTokenManager(testSecret, 15*time.Minute)

	r := gin.New()
	r.GET("/me", RequireAuth(tokens), func(c *gin.Context) {
		id, _ := CurrentIdentity(c)
		c.JSON(http.StatusOK, gin.H{"user_id": id.UserID})
	})
	r.GET("/manager-only", RequireAuth(tokens), RequireRole("manager", "owner"), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	cashier, _, _ := tokens.Issue(5, 1, []string{"cashier"}, time.Now())
	manager, _, _ := tokens.Issue(6, 2, []string{"manager"}, time.Now())

	tests := []struct {
		name   string
		path   string
		header string
		want   int
	}{
		{"no header", "/me", "", http.StatusUnauthorized},
		{"wrong scheme", "/me", "Basic " + cashier, http.StatusUnauthorized},
		{"garbage token", "/me", "Bearer nope", http.StatusUnauthorized},
		{"valid token", "/me", "Bearer " + cashier, http.StatusOK},
		{"lowercase bearer", "/me", "bearer " + cashier, http.StatusOK},
		{"missing role", "/manager-only", "Bearer " + cashier, http.StatusForbidden},
		{"has role", "/manager-only", "Bearer " + manager, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tt.want, w.Body.String())
			}
		})
	}
}
