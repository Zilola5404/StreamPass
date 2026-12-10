package middleware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"

	apperrors "streampass/shared/errors"
)

const adminActorContextKey contextKey = "admin_actor"

type AdminCredential struct {
	Actor string
	Key   string
}

func AdminActorFromContext(ctx context.Context) string {
	actor, _ := ctx.Value(adminActorContextKey).(string)
	return actor
}

// RequireAdminKey protects operator-only endpoints (publishing rule sets,
// publishing config) with a static, out-of-band shared secret rather than
// a full user session — the spec's Admin Panel is a separate module; this
// is the minimal server-side gate its API calls must pass until that
// module exists. The key is read from config/environment, never hardcoded
// (spec: "Запрещено использовать hardcode").
func RequireAdminKey(expectedKey string, operators ...AdminCredential) func(http.Handler) http.Handler {
	type credential struct {
		digest [sha256.Size]byte
		actor  string
	}
	keys := make([]credential, 0, len(operators)+1)
	if expectedKey != "" {
		digest := sha256.Sum256([]byte(expectedKey))
		keys = append(keys, credential{digest: digest, actor: "key-" + hex.EncodeToString(digest[:8])})
	}
	for _, operator := range operators {
		keys = append(keys, credential{digest: sha256.Sum256([]byte(operator.Key)), actor: operator.Actor})
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			provided := r.Header.Get("X-Admin-Key")
			digest := sha256.Sum256([]byte(provided))
			var actor string
			for _, key := range keys {
				if subtle.ConstantTimeCompare(digest[:], key.digest[:]) == 1 {
					actor = key.actor
				}
			}
			if provided == "" || actor == "" {
				writeForbidden(w)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), adminActorContextKey, actor)))
		})
	}
}

func writeForbidden(w http.ResponseWriter) {
	body, err := json.Marshal(struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{
		Error: struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}{Code: string(apperrors.CodeForbidden), Message: "invalid or missing admin key"},
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	if err == nil {
		_, _ = w.Write(body)
	}
}
