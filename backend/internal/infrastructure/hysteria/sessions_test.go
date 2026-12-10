package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testPolicy struct{}

func (testPolicy) SessionAllowed(_ context.Context, id string) (bool, error) {
	if id == "unavailable" {
		return false, errors.New("db unavailable")
	}
	return id == "valid", nil
}

func TestReconcileKicksOnlyConfirmedRevokedSessions(t *testing.T) {
	secret := strings.Repeat("a", 32)
	kicked := make(chan []string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secret {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /online":
			_ = json.NewEncoder(w).Encode(map[string]int{"valid": 1, "banned": 2, "unavailable": 3})
		case "POST /kick":
			var ids []string
			_ = json.NewDecoder(r.Body).Decode(&ids)
			kicked <- ids
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	sessions, err := NewSessions(server.URL, secret, testPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.Reconcile(context.Background()); err == nil {
		t.Fatal("expected the temporary lookup error to be reported")
	}
	select {
	case got := <-kicked:
		if len(got) != 1 || got[0] != "banned" {
			t.Fatalf("kicked = %v, expected only the banned account", got)
		}
	default:
		t.Fatal("no expired or banned sessions disconnected")
	}
}
