package auth

import (
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/apierror"
	"bakery-golang/internal/requestid"
)

const (
	refreshCookieName = "refresh_token"
	maxUserAgentLen   = 512
)

// CookieSettings controls the refresh token cookie.
type CookieSettings struct {
	// Path limits the cookie to the auth endpoints, e.g. /api/v1/auth.
	Path string
	// Secure sends the cookie over HTTPS only. Turn off for plain-http local dev.
	Secure bool
}

// Handler is the HTTP layer for /auth: it reads requests and writes JSON.
type Handler struct {
	svc    *Service
	cookie CookieSettings
}

func NewHandler(svc *Service, cookie CookieSettings) *Handler {
	return &Handler{svc: svc, cookie: cookie}
}

// RegisterRoutes adds the auth endpoints to rg. requireAuth protects /me.
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup, requireAuth gin.HandlerFunc) {
	rg.POST("/login", h.login)
	rg.POST("/refresh", h.refresh)
	rg.POST("/logout", h.logout)
	rg.GET("/me", requireAuth, h.me)
}

type loginRequest struct {
	Username string `json:"username" binding:"required,max=100"`
	Password string `json:"password" binding:"required,max=128"`
}

type tokenResponse struct {
	AccessToken string   `json:"access_token"`
	TokenType   string   `json:"token_type"`
	ExpiresIn   int      `json:"expires_in"` // seconds until the access token expires
	User        UserInfo `json:"user"`
	RequestID   string   `json:"request_id"`
}

func newTokenResponse(c *gin.Context, r TokenResult) tokenResponse {
	return tokenResponse{
		AccessToken: r.Access.Token,
		TokenType:   "Bearer",
		ExpiresIn:   int(time.Until(r.Access.ExpiresAt).Round(time.Second) / time.Second),
		User:        r.User,
		RequestID:   requestid.FromContext(c.Request.Context()),
	}
}

// meResponse is UserInfo with request_id next to its fields:
// {"id", "username", "full_name", "roles", "permissions", "request_id"}.
type meResponse struct {
	UserInfo
	RequestID string `json:"request_id"`
}

func newMeResponse(c *gin.Context, info UserInfo) meResponse {
	return meResponse{UserInfo: info, RequestID: requestid.FromContext(c.Request.Context())}
}

// POST /auth/login  {"username": "...", "password": "..."}
// 200: access token in the body, refresh token in an HttpOnly cookie.
func (h *Handler) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.Abort(c, http.StatusBadRequest, "username and password are required")
		return
	}

	res, err := h.svc.Login(c.Request.Context(), strings.TrimSpace(req.Username), req.Password, clientInfo(c))
	if errors.Is(err, ErrInvalidCredentials) {
		apierror.Abort(c, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		internalError(c, "login", err)
		return
	}

	h.setRefreshCookie(c, res.RefreshToken, res.RefreshExpiresAt)
	c.JSON(http.StatusOK, newTokenResponse(c, res.TokenResult))
}

// POST /auth/refresh  (refresh cookie, no body)
// 200: new access token. Call it when the access token expires or on page reload.
func (h *Handler) refresh(c *gin.Context) {
	token, _ := c.Cookie(refreshCookieName)
	res, err := h.svc.Refresh(c.Request.Context(), token)
	if errors.Is(err, ErrInvalidSession) {
		h.clearRefreshCookie(c)
		apierror.Abort(c, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		internalError(c, "refresh", err)
		return
	}
	c.JSON(http.StatusOK, newTokenResponse(c, res))
}

// POST /auth/logout  (refresh cookie, no body)
// 204: session revoked and cookie cleared. Works even if the access token has
// already expired, and is safe to call twice.
func (h *Handler) logout(c *gin.Context) {
	token, _ := c.Cookie(refreshCookieName)
	if err := h.svc.Logout(c.Request.Context(), token); err != nil {
		internalError(c, "logout", err)
		return
	}
	h.clearRefreshCookie(c)
	c.Status(http.StatusNoContent)
}

// GET /auth/me  (Authorization: Bearer <access token>)
func (h *Handler) me(c *gin.Context) {
	id, ok := CurrentIdentity(c)
	if !ok {
		apierror.Abort(c, http.StatusUnauthorized, "not logged in")
		return
	}
	info, err := h.svc.Me(c.Request.Context(), id.UserID)
	if errors.Is(err, ErrInvalidSession) {
		apierror.Abort(c, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		internalError(c, "me", err)
		return
	}
	c.JSON(http.StatusOK, newMeResponse(c, info))
}

func (h *Handler) setRefreshCookie(c *gin.Context, token string, expiresAt time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookieName,
		Value:    token,
		Path:     h.cookie.Path,
		Expires:  expiresAt,
		MaxAge:   int(time.Until(expiresAt) / time.Second),
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearRefreshCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     h.cookie.Path,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookie.Secure,
		SameSite: http.SameSiteStrictMode,
	})
}

func clientInfo(c *gin.Context) ClientInfo {
	ua := c.Request.UserAgent()
	if len(ua) > maxUserAgentLen {
		ua = ua[:maxUserAgentLen]
	}
	ip := c.ClientIP()
	if _, err := netip.ParseAddr(ip); err != nil {
		ip = ""
	}
	return ClientInfo{UserAgent: ua, IP: ip}
}

// internalError logs err (with request_id, via the request context) and hides
// it from the client behind a generic 500.
func internalError(c *gin.Context, op string, err error) {
	slog.ErrorContext(c.Request.Context(), "auth request failed", "op", op, "err", err)
	apierror.Abort(c, http.StatusInternalServerError, "internal server error")
}
