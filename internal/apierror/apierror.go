// Package apierror writes the API's error responses in one shape:
//
//	{"error": "<message for the user>", "request_id": "<X-Request-ID>"}
//
// The request ID lets a user quote the failing request and lets us find its
// log lines.
package apierror

import (
	"github.com/gin-gonic/gin"

	"bakery-golang/internal/requestid"
)

// Response is the JSON body of every error response.
type Response struct {
	Error     string `json:"error"`
	RequestID string `json:"request_id"`
}

// Abort writes the error response and stops the remaining handlers, so it
// works the same in middleware and in handlers.
func Abort(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, Response{
		Error:     message,
		RequestID: requestid.FromContext(c.Request.Context()),
	})
}
