package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/apierror"
)

// accessLog writes one slog line per request. It replaces gin.Logger so the
// line carries request_id like every other log line. The query string is left
// out so values in it don't end up in the logs.
func accessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		level := slog.LevelInfo
		if status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		slog.LogAttrs(c.Request.Context(), level, "request",
			slog.String("method", c.Request.Method),
			slog.String("path", c.Request.URL.Path),
			slog.Int("status", status),
			slog.Duration("latency", time.Since(start)),
			slog.String("ip", c.ClientIP()),
		)
	}
}

// recovered answers a panicking request with a JSON 500 that includes the
// request ID. gin.CustomRecovery has already logged the stack trace; this adds
// a slog line with request_id so the two can be matched.
func recovered(c *gin.Context, err any) {
	slog.ErrorContext(c.Request.Context(), "panic recovered", "err", err)
	apierror.Abort(c, http.StatusInternalServerError, "internal server error")
}
