package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestTelegramErrorsDoNotExposeBotToken(t *testing.T) {
	const token = "123456:local-test-value"
	c := New(token)
	c.http.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "dial", URL: req.URL.String(), Err: fmt.Errorf("connection reset")}
	})
	assertRedacted := func(err error, detail string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), detail) {
			t.Fatalf("expected a safe error with %q, got %v", detail, err)
		}
		if strings.Contains(err.Error(), "local-test-value") {
			t.Fatal("bot token leaked into an error")
		}
	}
	assertRedacted(c.SetWebhook(context.Background(), "https://example.test/telegram", ""), "connection reset")

	c.http.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		body, _ := json.Marshal(apiResponse{Description: "provider rejected token " + url.QueryEscape(token)})
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})
	assertRedacted(c.SetWebhook(context.Background(), "https://example.test/telegram", ""), "provider rejected token")
}
