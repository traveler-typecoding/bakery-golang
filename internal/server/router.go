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
	"bakery-golang/internal/inventory"
	"bakery-golang/internal/org"
	"bakery-golang/internal/requestid"
	"bakery-golang/internal/sales"
)

// Deps are the services the routes need. main.go builds them.
type Deps struct {
	Config    config.Config
	DB        *pgxpool.Pool
	Auth      *auth.Service
	Tokens    *auth.TokenManager
	Access    *access.Service
	Org       *org.Service
	Inventory *inventory.Service
	Sales     *sales.Service
}

// NewRouter returns the HTTP handler for the whole API.
//
//	GET  /health                 liveness + database check (for Docker, not proxied by nginx)
//	POST /api/v1/auth/login
//	POST /api/v1/auth/refresh
//	POST /api/v1/auth/logout
//	GET  /api/v1/auth/me         requires a Bearer token
//	     /api/v1/admin/...       roles, permissions, user access (super_admin only)
//	     /api/v1/outlets/...     outlets (outlets.* permissions)
//	     /api/v1/positions/...   positions (positions.* permissions)
//	     /api/v1/suppliers/...   suppliers (suppliers.* permissions)
//	     /api/v1/units/...       units of measure (units.* permissions)
//	     /api/v1/item-categories/... item categories (item_categories.* permissions)
//	     /api/v1/items/...       items (items.* permissions)
//	     /api/v1/customers/...   customers (customers.* permissions)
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

	// Roles, permissions and user access: super admins only.
	admin := api.Group("/admin", requireAuth, auth.RequireSuperAdmin())
	access.NewHandler(d.Access).RegisterRoutes(admin)

	// Business data: one permission check per route (super_admin always passes).
	org.NewHandler(d.Org).RegisterRoutes(api.Group("", requireAuth))
	inventory.NewHandler(d.Inventory).RegisterRoutes(api.Group("", requireAuth))
	sales.NewHandler(d.Sales).RegisterRoutes(api.Group("", requireAuth))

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
