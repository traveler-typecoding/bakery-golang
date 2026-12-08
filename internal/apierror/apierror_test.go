package apierror

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/requestid"
)

func TestAbort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(requestid.Middleware())
	reached := false
	r.GET("/", func(c *gin.Context) {
		Abort(c, http.StatusForbidden, "no")
	}, func(c *gin.Context) { reached = true })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", w.Code)
	}
	if reached {
		t.Error("handler after Abort ran")
	}
	var body Response
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	if body.Error != "no" {
		t.Errorf("error = %q, want no", body.Error)
	}
	if id := w.Header().Get(requestid.Header); id == "" || body.RequestID != id {
		t.Errorf("request_id = %q, header = %q; want equal and non-empty", body.RequestID, id)
	}
}
