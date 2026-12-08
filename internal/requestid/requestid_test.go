package requestid

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, FromContext(c.Request.Context()))
	})

	nginxID := "0f1e2d3c4b5a69788796a5b4c3d2e1f0"
	uuid := "3f2504e0-4f89-41d3-9a0c-0305e82c3301"

	tests := []struct {
		name     string
		incoming string
		keep     bool
	}{
		{"no header", "", false},
		{"nginx id", nginxID, true},
		{"uuid", uuid, true},
		{"too long", strings.Repeat("a", 65), false},
		{"space", "abc def", false},
		{"newline", "abc\nlevel=ERROR", false},
		{"quote", `abc"`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.incoming != "" {
				req.Header.Set(Header, tt.incoming)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			got := w.Header().Get(Header)
			if got == "" {
				t.Fatal("response has no X-Request-ID")
			}
			if body := w.Body.String(); body != got {
				t.Errorf("context id %q != header id %q", body, got)
			}
			if tt.keep && got != tt.incoming {
				t.Errorf("id = %q, want incoming %q", got, tt.incoming)
			}
			if !tt.keep && (got == tt.incoming || len(got) != 26) {
				t.Errorf("id = %q, want a new 26-character id", got)
			}
		})
	}
}

func TestMiddlewareNewIDPerRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	seen := map[string]bool{}
	for range 100 {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		id := w.Header().Get(Header)
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestLogHandler(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewLogHandler(slog.NewTextHandler(&buf, nil))).With("svc", "test")

	ctx := context.WithValue(context.Background(), ctxKey{}, "abc123")
	log.InfoContext(ctx, "with request")
	log.Info("without request")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %q", len(lines), buf.String())
	}
	if !strings.Contains(lines[0], "request_id=abc123") || !strings.Contains(lines[0], "svc=test") {
		t.Errorf("line 1 = %q, want request_id and svc", lines[0])
	}
	if strings.Contains(lines[1], "request_id") {
		t.Errorf("line 2 = %q, want no request_id", lines[1])
	}
}
