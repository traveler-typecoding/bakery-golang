package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/requestid"
)

func TestRequestIDInLogsAndPanicResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(requestid.NewLogHandler(slog.NewTextHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(prev) })

	gin.DefaultErrorWriter = &bytes.Buffer{} // keep the panic stack out of test output
	r := gin.New()
	r.Use(requestid.Middleware(), accessLog(), gin.CustomRecovery(recovered))
	r.GET("/boom", func(c *gin.Context) { panic("boom") })

	req := httptest.NewRequest(http.MethodGet, "/boom?secret=x", nil)
	req.Header.Set(requestid.Header, "nginx-id-1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if got := w.Header().Get(requestid.Header); got != "nginx-id-1" {
		t.Errorf("header = %q, want nginx-id-1", got)
	}
	var body struct {
		Error     string `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	if body.RequestID != "nginx-id-1" || body.Error != "internal server error" {
		t.Errorf("body = %+v", body)
	}

	out := logs.String()
	for _, want := range []string{
		`msg="panic recovered"`,
		"msg=request method=GET path=/boom status=500",
		"request_id=nginx-id-1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("logs missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret") {
		t.Errorf("query string leaked into logs:\n%s", out)
	}
	if n := strings.Count(out, "request_id=nginx-id-1"); n != 2 {
		t.Errorf("request_id appears %d times, want 2 (panic + access line):\n%s", n, out)
	}
}
