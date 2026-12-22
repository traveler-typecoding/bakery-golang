package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/requestid"
)

// The success bodies carry request_id next to their usual fields.
func TestSuccessBodiesIncludeRequestID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	user := UserInfo{ID: 7, Username: "owner", FullName: "Owner", Roles: []string{"owner"}, Permissions: []string{"outlets.read"}}

	r := gin.New()
	r.Use(requestid.Middleware())
	r.GET("/token", func(c *gin.Context) {
		c.JSON(http.StatusOK, newTokenResponse(c, TokenResult{
			Access: AccessToken{Token: "jwt", ExpiresAt: time.Now().Add(15 * time.Minute)},
			User:   user,
		}))
	})
	r.GET("/me", func(c *gin.Context) {
		c.JSON(http.StatusOK, newMeResponse(c, user))
	})

	for _, tc := range []struct {
		path string
		keys []string
	}{
		{"/token", []string{"access_token", "token_type", "expires_in", "user", "request_id"}},
		{"/me", []string{"id", "username", "full_name", "roles", "permissions", "request_id"}},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))

			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q: %v", w.Body.String(), err)
			}
			if len(body) != len(tc.keys) {
				t.Errorf("body has keys %v, want %v", body, tc.keys)
			}
			for _, k := range tc.keys {
				if _, ok := body[k]; !ok {
					t.Errorf("body %s is missing %q", w.Body.String(), k)
				}
			}
			if id := w.Header().Get(requestid.Header); id == "" || body["request_id"] != id {
				t.Errorf("request_id = %v, header = %q; want equal and non-empty", body["request_id"], id)
			}
		})
	}
}
