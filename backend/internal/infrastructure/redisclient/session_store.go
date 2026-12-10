package redisclient

import (
	"context"
	"errors"
	"strconv"
	"time"

	"streampass/backend/internal/domain/user"
	apperrors "streampass/shared/errors"
)

// sessionKeyPrefix namespaces refresh-token session keys in the shared
// Redis instance. Format: session:{userID}:{tokenID} -> "1".
const sessionKeyPrefix = "session"

// SessionStore implements user.SessionStore on top of the minimal Redis
// client. Each active refresh token is one key with a TTL matching its
// expiry, so Redis itself garbage-collects stale sessions.
type SessionStore struct {
	client *Client
}

// NewSessionStore builds a Redis-backed user.SessionStore.
func NewSessionStore(client *Client) *SessionStore {
	return &SessionStore{client: client}
}

func sessionKey(userID user.ID, tokenID user.RefreshTokenID) string {
	return sessionKeyPrefix + ":" + string(userID) + ":" + string(tokenID)
}

func sessionUserPrefix(userID user.ID) string {
	return sessionKeyPrefix + ":" + string(userID) + ":"
}

// Store persists a refresh token id for a user with a TTL.
func (s *SessionStore) Store(ctx context.Context, userID user.ID, tokenID user.RefreshTokenID, ttl time.Duration) error {
	return s.client.Set(ctx, sessionKey(userID, tokenID), "1", ttl)
}

// Old clients can refresh only sessions that have never been rotated.
func (s *SessionStore) IsValid(ctx context.Context, userID user.ID, tokenID user.RefreshTokenID) (bool, error) {
	ttl, err := s.refresh(ctx, userID, tokenID, "")
	return ttl > 0, err
}

func (s *SessionStore) Rotate(ctx context.Context, userID user.ID, current, next user.RefreshTokenID) (time.Duration, error) {
	return s.refresh(ctx, userID, current, next)
}

// The original session key stays stable so device removal and RevokeAll can
// invalidate the family even while refresh requests are in progress.
const refreshSessionScript = `
local value = redis.call('GET', KEYS[1])
if not value then return 0 end
local root = KEYS[1]
local current = value
if string.sub(value, 1, 6) == 'alias:' then
  root = ARGV[1] .. string.sub(value, 7)
  current = redis.call('GET', root)
end
if not current then return 0 end
if current ~= '1' and current ~= 'root:' .. ARGV[2] then
  redis.call('DEL', root)
  return -1
end
local ttl = redis.call('PTTL', root)
if ttl <= 0 then return 0 end
if ARGV[3] == '' then
  if current == '1' then return ttl end
  return 0
end
local original = string.sub(root, string.len(ARGV[1]) + 1)
redis.call('SET', KEYS[2], 'alias:' .. original, 'PX', ttl)
redis.call('SET', root, 'root:' .. ARGV[3], 'PX', ttl)
return ttl`

func (s *SessionStore) refresh(ctx context.Context, userID user.ID, current, next user.RefreshTokenID) (time.Duration, error) {
	prefix := sessionUserPrefix(userID)
	cn, err := s.client.getConn(ctx)
	if err != nil {
		return 0, err
	}
	reply, err := cn.do("EVAL", refreshSessionScript, "2", sessionKey(userID, current), sessionKey(userID, next),
		prefix, string(current), string(next))
	if err != nil {
		s.client.discard(cn)
		return 0, apperrors.Wrap(apperrors.CodeUnavailable, "redis refresh session failed", err)
	}
	s.client.release(cn)
	ttl, err := strconv.ParseInt(reply.str, 10, 64)
	if err != nil {
		return 0, apperrors.Wrap(apperrors.CodeUnavailable, "unexpected refresh session reply", err)
	}
	return time.Duration(ttl) * time.Millisecond, nil
}

// Revoke invalidates an entire session using either its device ID reference or a rotated token.
func (s *SessionStore) Revoke(ctx context.Context, userID user.ID, tokenID user.RefreshTokenID) error {
	key := sessionKey(userID, tokenID)
	value, err := s.client.Get(ctx, key)
	if apperrors.CodeOf(err) == apperrors.CodeNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	if len(value) > 6 && value[:6] == "alias:" {
		key = sessionKey(userID, user.RefreshTokenID(value[6:]))
	}
	if err := s.client.Del(ctx, key); err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return err
		}
		return apperrors.Wrap(apperrors.CodeInternal, "failed to revoke session", err)
	}
	return nil
}

// RevokeAll invalidates every session for a user.
func (s *SessionStore) RevokeAll(ctx context.Context, userID user.ID) error {
	return s.client.DelPrefix(ctx, sessionUserPrefix(userID))
}
