package userauth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	billinguserapp "github.com/chenyme/grok2api/backend/internal/application/billinguser"
	"github.com/chenyme/grok2api/backend/internal/domain/billinguser"
	"github.com/chenyme/grok2api/backend/internal/infra/security"
	"github.com/chenyme/grok2api/backend/internal/repository"
)

var (
	ErrInvalidCredentials      = errors.New("用户名或密码错误")
	ErrInvalidSession          = errors.New("用户会话无效")
	ErrUserDisabled            = errors.New("用户已被禁用")
	ErrInvalidPassword         = errors.New("新密码至少需要 8 个字符")
	ErrLoginRateLimited        = errors.New("用户登录尝试过于频繁")
	ErrRegistrationRateLimited = errors.New("注册尝试过于频繁")
	ErrInvalidRegistration     = errors.New("注册信息无效")
	ErrRegistrationConflict    = errors.New("用户名已存在")
	ErrRuntimeUnavailable      = errors.New("用户认证服务暂不可用")
)

var registrationUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

type Tokens struct {
	AccessToken           string
	AccessTokenExpiresAt  time.Time
	RefreshToken          string
	RefreshTokenExpiresAt time.Time
}

type Service struct {
	users             repository.BillingUserRepository
	sessions          repository.BillingUserSessionRepository
	tokens            *security.TokenService
	accessTTL         time.Duration
	refreshTTL        time.Duration
	loginLimiter      repository.RateLimiter
	registrations     *billinguserapp.Service
	dummyPasswordHash string
}

func NewService(users repository.BillingUserRepository, sessions repository.BillingUserSessionRepository, tokens *security.TokenService, accessTTL, refreshTTL time.Duration) *Service {
	dummyHash, _ := security.HashPassword("grok2api-invalid-user-password")
	return &Service{users: users, sessions: sessions, tokens: tokens, accessTTL: accessTTL, refreshTTL: refreshTTL, dummyPasswordHash: dummyHash}
}

func (s *Service) SetLoginRateLimiter(limiter repository.RateLimiter) { s.loginLimiter = limiter }

func (s *Service) SetRegistrationService(registrations *billinguserapp.Service) {
	s.registrations = registrations
}

func (s *Service) Register(ctx context.Context, username, password, remoteAddress string) (billinguser.User, Tokens, error) {
	username = strings.TrimSpace(username)
	if len(username) < 10 || len(username) > 100 || !registrationUsernamePattern.MatchString(username) {
		return billinguser.User{}, Tokens{}, ErrInvalidRegistration
	}
	if len(password) < 8 || len(password) > 128 {
		return billinguser.User{}, Tokens{}, ErrInvalidPassword
	}
	if s.registrations == nil {
		return billinguser.User{}, Tokens{}, ErrRuntimeUnavailable
	}
	if err := s.checkRegistrationRate(ctx, remoteAddress); err != nil {
		return billinguser.User{}, Tokens{}, err
	}
	created, err := s.registrations.Create(ctx, billinguserapp.CreateInput{
		Username: username, DisplayName: username, Password: password, Enabled: true,
		InitialCreditUSDTicks: 0, RPMLimit: 0, MaxConcurrent: 0,
	})
	if err != nil {
		switch {
		case errors.Is(err, billinguserapp.ErrConflict):
			return billinguser.User{}, Tokens{}, ErrRegistrationConflict
		case errors.Is(err, billinguserapp.ErrInvalidInput):
			return billinguser.User{}, Tokens{}, ErrInvalidRegistration
		default:
			return billinguser.User{}, Tokens{}, fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
		}
	}
	tokens, err := s.createSession(ctx, created.View.User.ID)
	if err != nil {
		_ = s.registrations.Delete(ctx, created.View.User.ID)
		return billinguser.User{}, Tokens{}, fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
	}
	return created.View.User, tokens, nil
}

func (s *Service) Login(ctx context.Context, username, password, remoteAddress string) (billinguser.User, Tokens, error) {
	username = strings.TrimSpace(username)
	if err := s.checkLoginRate(ctx, username, remoteAddress); err != nil {
		return billinguser.User{}, Tokens{}, err
	}
	value, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		_ = security.VerifyPassword(s.dummyPasswordHash, password)
		if !errors.Is(err, repository.ErrNotFound) {
			return billinguser.User{}, Tokens{}, fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
		}
		return billinguser.User{}, Tokens{}, ErrInvalidCredentials
	}
	if !security.VerifyPassword(value.PasswordHash, password) {
		return billinguser.User{}, Tokens{}, ErrInvalidCredentials
	}
	if !value.Enabled {
		return billinguser.User{}, Tokens{}, ErrUserDisabled
	}
	tokens, err := s.createSession(ctx, value.ID)
	return value, tokens, err
}

func (s *Service) Refresh(ctx context.Context, rawRefreshToken string) (Tokens, error) {
	hash := security.HashToken(rawRefreshToken)
	session, err := s.sessions.GetByTokenHash(ctx, hash)
	if err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			return Tokens{}, fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
		}
		return Tokens{}, ErrInvalidSession
	}
	if !time.Now().UTC().Before(session.ExpiresAt) {
		return Tokens{}, ErrInvalidSession
	}
	user, err := s.users.Get(ctx, session.UserID)
	if err != nil || !user.Enabled {
		return Tokens{}, ErrInvalidSession
	}
	accessToken, accessExpiresAt, err := s.tokens.CreateUserAccessToken(user.ID, session.ID, s.accessTTL)
	if err != nil {
		return Tokens{}, err
	}
	refreshToken, err := security.NewOpaqueToken(32)
	if err != nil {
		return Tokens{}, err
	}
	refreshExpiresAt := time.Now().UTC().Add(s.refreshTTL)
	if err := s.sessions.Rotate(ctx, session.ID, hash, security.HashToken(refreshToken), refreshExpiresAt); err != nil {
		if errors.Is(err, repository.ErrConflict) || errors.Is(err, repository.ErrNotFound) {
			return Tokens{}, ErrInvalidSession
		}
		return Tokens{}, err
	}
	return Tokens{AccessToken: accessToken, AccessTokenExpiresAt: accessExpiresAt, RefreshToken: refreshToken, RefreshTokenExpiresAt: refreshExpiresAt}, nil
}

func (s *Service) Logout(ctx context.Context, rawRefreshToken string) error {
	if strings.TrimSpace(rawRefreshToken) == "" {
		return nil
	}
	session, err := s.sessions.GetByTokenHash(ctx, security.HashToken(rawRefreshToken))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
	}
	if err := s.sessions.Revoke(ctx, session.ID); err != nil && !errors.Is(err, repository.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
	}
	return nil
}

func (s *Service) AuthenticateAccess(ctx context.Context, rawAccessToken string) (billinguser.User, error) {
	identity, err := s.tokens.ParseUserAccessToken(rawAccessToken)
	if err != nil {
		return billinguser.User{}, ErrInvalidSession
	}
	session, err := s.sessions.GetByID(ctx, identity.SessionID)
	if err != nil || session.UserID != identity.UserID || !time.Now().UTC().Before(session.ExpiresAt) {
		return billinguser.User{}, ErrInvalidSession
	}
	value, err := s.users.Get(ctx, identity.UserID)
	if err != nil || !value.Enabled {
		return billinguser.User{}, ErrInvalidSession
	}
	return value, nil
}

func (s *Service) ChangePassword(ctx context.Context, userID uint64, currentPassword, newPassword string) error {
	if len(newPassword) < 8 || len(newPassword) > 128 {
		return ErrInvalidPassword
	}
	value, err := s.users.Get(ctx, userID)
	if err != nil || !security.VerifyPassword(value.PasswordHash, currentPassword) {
		return ErrInvalidCredentials
	}
	value.PasswordHash, err = security.HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.users.UpdateProfileAndRevokeSessions(ctx, value)
	return err
}

func (s *Service) createSession(ctx context.Context, userID uint64) (Tokens, error) {
	refreshToken, err := security.NewOpaqueToken(32)
	if err != nil {
		return Tokens{}, err
	}
	refreshExpiresAt := time.Now().UTC().Add(s.refreshTTL)
	session, err := s.sessions.Create(ctx, billinguser.Session{UserID: userID, RefreshTokenHash: security.HashToken(refreshToken), ExpiresAt: refreshExpiresAt})
	if err != nil {
		return Tokens{}, err
	}
	accessToken, accessExpiresAt, err := s.tokens.CreateUserAccessToken(userID, session.ID, s.accessTTL)
	if err != nil {
		_ = s.sessions.Revoke(ctx, session.ID)
		return Tokens{}, err
	}
	return Tokens{AccessToken: accessToken, AccessTokenExpiresAt: accessExpiresAt, RefreshToken: refreshToken, RefreshTokenExpiresAt: refreshExpiresAt}, nil
}

func (s *Service) checkLoginRate(ctx context.Context, username, remoteAddress string) error {
	if s.loginLimiter == nil {
		return nil
	}
	now := time.Now().UTC()
	for _, item := range []struct {
		key   string
		limit int
	}{
		{key: "user-login:ip:" + security.HashToken(strings.TrimSpace(remoteAddress)), limit: 30},
		{key: "user-login:user:" + security.HashToken(strings.ToLower(username)), limit: 12},
	} {
		allowed, err := s.loginLimiter.Allow(ctx, item.key, item.limit, now)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
		}
		if !allowed {
			return ErrLoginRateLimited
		}
	}
	return nil
}

func (s *Service) checkRegistrationRate(ctx context.Context, remoteAddress string) error {
	if s.loginLimiter == nil {
		return nil
	}
	allowed, err := s.loginLimiter.Allow(ctx, "user-register:ip:"+security.HashToken(strings.TrimSpace(remoteAddress)), 5, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRuntimeUnavailable, err)
	}
	if !allowed {
		return ErrRegistrationRateLimited
	}
	return nil
}
