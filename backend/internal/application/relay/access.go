package relay

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"

	"streampass/backend/internal/domain/user"
	apperrors "streampass/shared/errors"
)

type relayAccounts interface {
	FindByID(context.Context, user.ID) (*user.User, error)
}

// Access issues per-account relay credentials and checks current entitlement.
type Access struct {
	accounts relayAccounts
	key      []byte
	now      func() time.Time
}

func NewAccess(accounts relayAccounts, key string, now func() time.Time) (*Access, error) {
	if len(key) < 32 {
		return nil, errors.New("relay access key must be at least 32 bytes")
	}
	return &Access{accounts: accounts, key: []byte(key), now: now}, nil
}

// Credential returns the password for the authenticated account.
func (a *Access) Credential(ctx context.Context, id user.ID) (string, error) {
	u, err := a.accounts.FindByID(ctx, id)
	if err != nil {
		return "", err
	}
	if !u.IsSubscriptionActive(a.now()) {
		return "", apperrors.New(apperrors.CodeForbidden, "relay access unavailable")
	}
	return a.digest(u, "credential"), nil
}

// Authenticate returns a distinct Traffic Stats ID for each connection.
// Hysteria consumes a pending kick when the first connection with that ID
// next sends or receives traffic.
func (a *Access) Authenticate(ctx context.Context, credential string) (string, error) {
	u, err := a.match(ctx, credential, "credential")
	if err != nil || u == nil {
		return "", err
	}
	nonce := rand.Text()
	return string(u.ID) + ":" + a.digest(u, "session:"+nonce) + ":" + nonce, nil
}

func (a *Access) SessionAllowed(ctx context.Context, id string) (bool, error) {
	presented, purpose := id, "session"
	if parts := strings.SplitN(id, ":", 3); len(parts) == 3 {
		if len(parts[2]) == 0 || len(parts[2]) > 128 {
			return false, nil
		}
		presented = parts[0] + ":" + parts[1]
		purpose += ":" + parts[2]
	}
	u, err := a.match(ctx, presented, purpose)
	return u != nil, err
}

func (a *Access) match(ctx context.Context, presented, purpose string) (*user.User, error) {
	id, secret, ok := strings.Cut(presented, ":")
	if !ok || id == "" || len(id) > 128 || len(secret) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return nil, nil
	}
	u, err := a.accounts.FindByID(ctx, user.ID(id))
	if apperrors.CodeOf(err) == apperrors.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !u.IsSubscriptionActive(a.now()) || !hmac.Equal([]byte(secret), []byte(a.digest(u, purpose))) {
		return nil, nil
	}
	return u, nil
}

func (a *Access) digest(u *user.User, purpose string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(purpose + "\x00" + string(u.ID) + "\x00" + u.PasswordHash))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func PersonalURI(raw string, id user.ID, password string) (string, error) {
	uri, err := url.Parse(raw)
	if err != nil || (uri.Scheme != "hysteria2" && uri.Scheme != "hy2") || uri.Host == "" {
		return "", errors.New("invalid Hysteria URI in relay catalog")
	}
	uri.User = url.UserPassword(string(id), password)
	return uri.String(), nil
}
