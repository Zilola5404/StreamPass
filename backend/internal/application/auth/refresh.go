package auth

import (
	"context"
	"log/slog"
	"time"

	"streampass/backend/internal/domain/user"
	apperrors "streampass/shared/errors"
	"streampass/shared/logger"
)

// RefreshUseCase implements "POST /refresh": mints a new access token when
// the client presents a valid, non-revoked refresh token.
type RefreshUseCase struct {
	findUser func(context.Context, user.ID) (*user.User, error)
	tokens   TokenIssuer
	sessions user.SessionStore
	log      *logger.Logger
}

// NewRefreshUseCase wires the use case via constructor injection.
func NewRefreshUseCase(findUser func(context.Context, user.ID) (*user.User, error), tokens TokenIssuer, sessions user.SessionStore, log *logger.Logger) *RefreshUseCase {
	return &RefreshUseCase{findUser: findUser, tokens: tokens, sessions: sessions, log: log.With("refresh")}
}

// AccessToken is the refresh response, including a replacement refresh token for compatible clients.
type AccessToken struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

// Execute validates the refresh token session and issues a fresh access token.
func (uc *RefreshUseCase) Execute(ctx context.Context, refreshToken string, rotate bool) (*AccessToken, error) {
	if refreshToken == "" {
		return nil, apperrors.New(apperrors.CodeInvalidInput, "refresh_token must not be empty").
			WithDetails(map[string]any{"field": "refresh_token"})
	}

	userID, tokenID, err := uc.tokens.ParseRefreshToken(refreshToken)
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeTokenInvalid, "invalid refresh token", err)
	}
	account, err := uc.findUser(ctx, userID)
	if apperrors.CodeOf(err) == apperrors.CodeNotFound {
		return nil, apperrors.New(apperrors.CodeTokenInvalid, "refresh token revoked or expired")
	}
	if err != nil {
		return nil, err
	}
	if account.IsBanned() {
		return nil, apperrors.New(apperrors.CodeForbidden, "аккаунт заблокирован")
	}

	access, accessExp, err := uc.tokens.IssueAccessToken(userID)
	if err != nil {
		uc.log.Error(ctx, err)
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to issue access token", err)
	}

	result := &AccessToken{AccessToken: access, AccessExpiresAt: accessExp}
	if rotate {
		replacement, nextID, nextExpiry, err := uc.tokens.IssueRefreshToken(userID)
		if err != nil {
			return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to issue replacement refresh token", err)
		}
		ttl, err := uc.sessions.Rotate(ctx, userID, tokenID, nextID)
		if err != nil {
			return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to rotate session", err)
		}
		if ttl < 0 {
			uc.log.Info(ctx, "refresh token reuse revoked a session", slog.String("user_id", string(userID)))
		}
		if ttl <= 0 {
			return nil, apperrors.New(apperrors.CodeTokenInvalid, "refresh token revoked or expired")
		}
		result.RefreshToken = replacement
		result.RefreshExpiresAt = time.Now().UTC().Add(ttl)
		if nextExpiry.Before(result.RefreshExpiresAt) {
			result.RefreshExpiresAt = nextExpiry
		}
		return result, nil
	}
	valid, err := uc.sessions.IsValid(ctx, userID, tokenID)
	if err != nil {
		uc.log.Error(ctx, err)
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to validate session", err)
	}
	if !valid {
		return nil, apperrors.New(apperrors.CodeTokenInvalid, "refresh token revoked or expired")
	}
	return result, nil
}
