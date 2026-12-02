package auth

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

const identityKey = "auth.identity"

// Identity is the logged-in user of the current request, taken from the
// access token. It is not re-read from the database.
type Identity struct {
	UserID    int64
	SessionID int64
	Roles     []string
}

// HasAnyRole reports whether the user holds at least one of the given roles.
func (i Identity) HasAnyRole(codes ...string) bool {
	return slices.ContainsFunc(codes, func(c string) bool { return slices.Contains(i.Roles, c) })
}

// RequireAuth rejects requests without a valid "Authorization: Bearer <token>"
// header and stores the Identity for later handlers.
func RequireAuth(tokens *TokenManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok {
			abortJSON(c, http.StatusUnauthorized, "missing bearer token")
			return
		}
		claims, err := tokens.Parse(raw)
		if err != nil {
			abortJSON(c, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		userID, err := claims.UserID()
		if err != nil {
			abortJSON(c, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		c.Set(identityKey, Identity{UserID: userID, SessionID: claims.SessionID, Roles: claims.Roles})
		c.Next()
	}
}

// RequireRole allows the request if the user holds any of the given roles.
// Use it after RequireAuth.
func RequireRole(codes ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := CurrentIdentity(c)
		if !ok {
			abortJSON(c, http.StatusUnauthorized, "not logged in")
			return
		}
		if !id.HasAnyRole(codes...) {
			abortJSON(c, http.StatusForbidden, "you don't have permission for this action")
			return
		}
		c.Next()
	}
}

// CurrentIdentity returns the Identity stored by RequireAuth.
func CurrentIdentity(c *gin.Context) (Identity, bool) {
	v, ok := c.Get(identityKey)
	if !ok {
		return Identity{}, false
	}
	id, ok := v.(Identity)
	return id, ok
}

func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

func abortJSON(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": message})
}
