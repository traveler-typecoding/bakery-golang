// Package server builds the Gin router and registers every API route.
package server

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"bakery-golang/internal/access"
	"bakery-golang/internal/apierror"
	"bakery-golang/internal/auth"
	"bakery-golang/internal/config"
	"bakery-golang/internal/requestid"
)

// Deps are the services the routes need. main.go builds them.
type Deps struct {
	Config config.Config
	DB     *pgxpool.Pool
	Auth   *auth.Service
	Tokens *auth.TokenManager
	Access *access.Service
}

// NewRouter returns the HTTP handler for the whole API.
//
//	GET  /health                 liveness + database check (for Docker, not proxied by nginx)
//	POST /api/v1/auth/login
//	POST /api/v1/auth/refresh
//	POST /api/v1/auth/logout
//	GET  /api/v1/auth/me         requires a Bearer token
//	     /api/v1/admin/...       roles, permissions, user access (super_admin only)
func NewRouter(d Deps) (*gin.Engine, error) {
	r := gin.New()
	// requestid first so the access log and recovery can use the ID. Recovery
	// sits inside accessLog, so a panic is logged with status 500.
	r.Use(requestid.Middleware(), accessLog(), gin.CustomRecovery(recovered))
	if err := r.SetTrustedProxies(d.Config.TrustedProxies); err != nil {
		return nil, fmt.Errorf("TRUSTED_PROXIES: %w", err)
	}

	r.GET("/health", health(d.DB))
	r.NoRoute(func(c *gin.Context) {
		apierror.Abort(c, http.StatusNotFound, "not found")
	})

	api := r.Group("/api/v1")
	requireAuth := auth.RequireAuth(d.Tokens)

	authGroup := api.Group("/auth")
	auth.NewHandler(d.Auth, auth.CookieSettings{
		Path:   authGroup.BasePath(),
		Secure: d.Config.CookieSecure,
	}).RegisterRoutes(authGroup, requireAuth)

	// Roles (Groups), permissions and user access: super admins only.
	admin := api.Group("/admin", requireAuth, auth.RequireSuperAdmin())
	access.NewHandler(d.Access).RegisterRoutes(admin)

	// Later, one permission check per route (super_admin always passes), e.g.:
	//   outlets := api.Group("/outlets", requireAuth)
	//   outlets.GET("", auth.RequirePermission("outlets", auth.ActionRead), ...)
	//   outlets.POST("", auth.RequirePermission("outlets", auth.ActionCreate), ...)

	return r, nil
}

func health(db *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status":     "error",
				"database":   "unreachable",
				"request_id": requestid.FromContext(ctx),
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok", "request_id": requestid.FromContext(ctx)})
	}
}
