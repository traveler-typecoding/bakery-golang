package auth

import (
	"bakery-golang/internal/apierror"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

const identityKey = "auth.identity"

// Identity is the logged-in user of the current request, taken from the
// access token. It is not re-read from the database.
type Identity struct {
	UserID      int64
	SessionID   int64
	Roles       []string
	Permissions []string // e.g. "outlets.create"
}

// HasAnyRole reports whether the user holds at least one of the given roles.
func (i Identity) HasAnyRole(codes ...string) bool {
	return slices.ContainsFunc(codes, func(c string) bool { return slices.Contains(i.Roles, c) })
}

// IsSuperAdmin reports whether the user holds the root role.
func (i Identity) IsSuperAdmin() bool {
	return slices.Contains(i.Roles, RoleSuperAdmin)
}

// Can reports whether the user may do action on resource. A super admin may
// do everything.
func (i Identity) Can(resource, action string) bool {
	return i.IsSuperAdmin() || slices.Contains(i.Permissions, PermissionCode(resource, action))
}

// RequireAuth rejects requests without a valid "Authorization: Bearer <token>"
// header and stores the Identity for later handlers.
func RequireAuth(tokens *TokenManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok {
			apierror.Abort(c, http.StatusUnauthorized, "missing bearer token")
			return
		}
		claims, err := tokens.Parse(raw)
		if err != nil {
			apierror.Abort(c, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		userID, err := claims.UserID()
		if err != nil {
			apierror.Abort(c, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		c.Set(identityKey, Identity{
			UserID:      userID,
			SessionID:   claims.SessionID,
			Roles:       claims.Roles,
			Permissions: claims.Permissions,
		})
		c.Next()
	}
}

// RequirePermission allows the request if the user may do action on resource,
// e.g. RequirePermission("outlets", auth.ActionCreate). Super admins always
// pass. Use it after RequireAuth.
func RequirePermission(resource, action string) gin.HandlerFunc {
	return require(func(id Identity) bool { return id.Can(resource, action) })
}

// RequireRole allows the request if the user holds any of the given roles.
// Super admins always pass. Use it after RequireAuth. Prefer RequirePermission
// for data access, so it can be changed per group and per user.
func RequireRole(codes ...string) gin.HandlerFunc {
	return require(func(id Identity) bool { return id.IsSuperAdmin() || id.HasAnyRole(codes...) })
}

// RequireSuperAdmin allows only super admins, e.g. for managing permissions.
func RequireSuperAdmin() gin.HandlerFunc {
	return require(Identity.IsSuperAdmin)
}

func require(allowed func(Identity) bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := CurrentIdentity(c)
		if !ok {
			apierror.Abort(c, http.StatusUnauthorized, "not logged in")
			return
		}
		if !allowed(id) {
			apierror.Abort(c, http.StatusForbidden, "you don't have permission for this action")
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
