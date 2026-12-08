// Package requestid gives every HTTP request an ID, returns it in the
// X-Request-ID response header and adds it to every log line written with
// that request's context.
//
// Behind nginx the ID comes from nginx ($request_id), so the nginx access log
// and the backend log share it. Called directly (dev, Postman), the backend
// makes its own.
package requestid

import (
	"context"
	"crypto/rand"
	"log/slog"

	"github.com/gin-gonic/gin"
)

// Header is the request and response header that carries the ID.
const Header = "X-Request-ID"

const maxLen = 64

type ctxKey struct{}

// Middleware takes the incoming X-Request-ID if it looks safe, otherwise
// generates a new one. It stores the ID in the request context and sets it on
// the response. Register it before any other middleware.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(Header)
		if !valid(id) {
			id = rand.Text() // 26 random base32 characters
		}
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxKey{}, id))
		c.Header(Header, id)
		c.Next()
	}
}

// FromContext returns the request ID, or "" outside a request.
func FromContext(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// valid accepts 1-64 letters, digits, '-', '_' or '.'. That covers nginx's
// $request_id (32 hex characters) and UUIDs, and keeps spaces, newlines and
// other log-breaking input from clients out of the logs.
func valid(id string) bool {
	if id == "" || len(id) > maxLen {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

// NewLogHandler wraps h so that records logged with a request context
// (slog.InfoContext, slog.ErrorContext, ...) get a request_id attribute.
func NewLogHandler(h slog.Handler) slog.Handler {
	return logHandler{h}
}

type logHandler struct{ slog.Handler }

func (h logHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := FromContext(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.Handler.Handle(ctx, r)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}
