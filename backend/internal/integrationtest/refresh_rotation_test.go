package integrationtest

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"streampass/backend/internal/application/auth"
	"streampass/backend/internal/domain/user"
	"streampass/backend/internal/infrastructure/http/handler"
	"streampass/backend/internal/infrastructure/redisclient"
	"streampass/backend/internal/infrastructure/security"
	"streampass/shared/logger"
)

func TestRefreshRotationWithRedis(t *testing.T) {
	RequireDocker(t)
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: "redis:7-alpine", ExposedPorts: []string{"6379/tcp"},
			WaitingFor: wait.ForListeningPort("6379/tcp").WithStartupTimeout(time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	host, err := container.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := container.MappedPort(ctx, "6379/tcp")
	if err != nil {
		t.Fatal(err)
	}
	store := redisclient.NewSessionStore(redisclient.New(redisclient.Config{Addr: net.JoinHostPort(host, port.Port())}))
	issuer := security.NewJWTTokenIssuer(testJWTSecret, 15*time.Minute, time.Hour)
	findUser := func(_ context.Context, id user.ID) (*user.User, error) { return &user.User{ID: id}, nil }
	refresh := auth.NewRefreshUseCase(findUser, issuer, store, logger.New("test", "error"))
	server := httptest.NewServer(http.HandlerFunc(handler.NewAuthHandler(&auth.Service{Refresh: refresh}).Refresh))
	t.Cleanup(server.Close)
	const account user.ID = "rotation-test"
	newSession := func() (string, user.RefreshTokenID) {
		t.Helper()
		token, id, _, err := issuer.IssueRefreshToken(account)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Store(ctx, account, id, 10*time.Minute); err != nil {
			t.Fatal(err)
		}
		return token, id
	}

	rotationHeader := map[string]string{"X-StreamPass-Refresh": "rotate"}
	callRefresh := func(token string, rotate bool) (int, map[string]any) {
		t.Helper()
		var headers map[string]string
		if rotate {
			headers = rotationHeader
		}
		code, body, _ := postJSON(t, server, "/refresh", map[string]string{"refresh_token": token}, headers)
		return code, body
	}

	legacy, _ := newSession()
	original, _ := newSession()
	code, first := callRefresh(original, true)
	if code != http.StatusOK {
		t.Fatalf("rotation status: %d", code)
	}
	tokens := decodeTokens(t, first)
	expiryRaw, _ := first["refresh_expires_at"].(string)
	expiry, err := time.Parse(time.RFC3339, expiryRaw)
	if err != nil || expiry.After(time.Now().Add(10*time.Minute)) {
		t.Fatal("rotation exceeded the original lifetime")
	}
	if code, _ := callRefresh(tokens.RefreshToken, false); code != http.StatusUnauthorized {
		t.Fatalf("legacy route accepted rotated token: %d", code)
	}
	if code, _ := callRefresh(original, false); code != http.StatusUnauthorized {
		t.Fatalf("replay accepted: %d", code)
	}
	if code, _ := callRefresh(tokens.RefreshToken, true); code != http.StatusUnauthorized {
		t.Fatalf("replayed family still active: %d", code)
	}
	if code, body := callRefresh(legacy, false); code != http.StatusOK || body["refresh_token"] != nil {
		t.Fatalf("legacy client or other session affected: %d", code)
	}

	original, deviceTokenID := newSession()
	code, body := callRefresh(original, true)
	if code != http.StatusOK {
		t.Fatalf("rotation status: %d", code)
	}
	if err := store.Revoke(ctx, account, deviceTokenID); err != nil {
		t.Fatal(err)
	}
	if code, _ := callRefresh(decodeTokens(t, body).RefreshToken, true); code != http.StatusUnauthorized {
		t.Fatalf("device removal left its family active: %d", code)
	}
}
