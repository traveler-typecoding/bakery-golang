package auth

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrInvalidCredentials covers unknown username, wrong password and
	// deactivated users, so the response doesn't reveal which one it was.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrInvalidSession means the refresh token is unknown, expired or revoked,
	// or the user has been deactivated since logging in.
	ErrInvalidSession = errors.New("session expired or revoked")
)

// Service holds the login rules. It knows nothing about HTTP.
type Service struct {
	repo       *Repository
	tokens     *TokenManager
	refreshTTL time.Duration
	now        func() time.Time
}

func NewService(repo *Repository, tokens *TokenManager, refreshTTL time.Duration) *Service {
	return &Service{repo: repo, tokens: tokens, refreshTTL: refreshTTL, now: time.Now}
}

// ClientInfo describes the device that logs in; stored on the session.
type ClientInfo struct {
	UserAgent string
	IP        string
}

// AccessToken is a signed JWT and its expiry.
type AccessToken struct {
	Token     string
	ExpiresAt time.Time
}

// TokenResult is returned by Login and Refresh.
type TokenResult struct {
	Access AccessToken
	User   UserInfo
}

// LoginResult adds the refresh token, which the handler puts in a cookie.
type LoginResult struct {
	TokenResult
	RefreshToken     string
	RefreshExpiresAt time.Time
}

// Login checks the password and starts a new session.
func (s *Service) Login(ctx context.Context, username, password string, client ClientInfo) (LoginResult, error) {
	u, err := s.repo.FindUserByUsername(ctx, username)
	if errors.Is(err, ErrNotFound) {
		checkPassword(dummyHash(), password)
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	// Check the password before is_active, so an inactive account gives the
	// same answer as a wrong password.
	if !checkPassword(u.PasswordHash, password) || !u.CanLogIn() {
		return LoginResult{}, ErrInvalidCredentials
	}

	roles, err := s.repo.RoleCodes(ctx, u.ID)
	if err != nil {
		return LoginResult{}, err
	}

	now := s.now()
	refreshToken, refreshHash := newRefreshToken()
	refreshExpiresAt := now.Add(s.refreshTTL)
	sessionID, err := s.repo.CreateSession(ctx, NewSession{
		UserID:    u.ID,
		TokenHash: refreshHash,
		UserAgent: client.UserAgent,
		IP:        client.IP,
		ExpiresAt: refreshExpiresAt,
	})
	if err != nil {
		return LoginResult{}, err
	}

	access, err := s.issueAccess(u.ID, sessionID, roles, now)
	if err != nil {
		return LoginResult{}, err
	}
	if err := s.repo.UpdateLastLogin(ctx, u.ID); err != nil {
		return LoginResult{}, err
	}

	return LoginResult{
		TokenResult:      TokenResult{Access: access, User: userInfo(u, roles)},
		RefreshToken:     refreshToken,
		RefreshExpiresAt: refreshExpiresAt,
	}, nil
}

// Refresh issues a new access token for a valid session. Roles are re-read,
// so role changes take effect at the next refresh.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (TokenResult, error) {
	if refreshToken == "" {
		return TokenResult{}, ErrInvalidSession
	}
	sess, err := s.repo.FindSessionByTokenHash(ctx, hashRefreshToken(refreshToken))
	if errors.Is(err, ErrNotFound) {
		return TokenResult{}, ErrInvalidSession
	}
	if err != nil {
		return TokenResult{}, err
	}
	now := s.now()
	if !sess.ValidAt(now) {
		return TokenResult{}, ErrInvalidSession
	}

	u, roles, err := s.activeUser(ctx, sess.UserID)
	if err != nil {
		return TokenResult{}, err
	}
	access, err := s.issueAccess(u.ID, sess.ID, roles, now)
	if err != nil {
		return TokenResult{}, err
	}
	return TokenResult{Access: access, User: userInfo(u, roles)}, nil
}

// Logout revokes the session. An empty or unknown token is not an error.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	return s.repo.RevokeSession(ctx, hashRefreshToken(refreshToken))
}

// Me returns the current user with fresh data from the database.
func (s *Service) Me(ctx context.Context, userID int64) (UserInfo, error) {
	u, roles, err := s.activeUser(ctx, userID)
	if err != nil {
		return UserInfo{}, err
	}
	return userInfo(u, roles), nil
}

// activeUser loads a user and their roles; ErrInvalidSession if the user is
// gone or deactivated.
func (s *Service) activeUser(ctx context.Context, userID int64) (User, []string, error) {
	u, err := s.repo.FindUserByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return User{}, nil, ErrInvalidSession
	}
	if err != nil {
		return User{}, nil, err
	}
	if !u.CanLogIn() {
		return User{}, nil, ErrInvalidSession
	}
	roles, err := s.repo.RoleCodes(ctx, u.ID)
	if err != nil {
		return User{}, nil, err
	}
	return u, roles, nil
}

func (s *Service) issueAccess(userID, sessionID int64, roles []string, now time.Time) (AccessToken, error) {
	token, expiresAt, err := s.tokens.Issue(userID, sessionID, roles, now)
	if err != nil {
		return AccessToken{}, err
	}
	return AccessToken{Token: token, ExpiresAt: expiresAt}, nil
}

func userInfo(u User, roles []string) UserInfo {
	return UserInfo{ID: u.ID, Username: u.Username, FullName: u.FullName, Roles: roles}
}
