package hysteria

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"streampass/shared/logger"
)

type SessionPolicy interface {
	SessionAllowed(context.Context, string) (bool, error)
}

type Sessions struct {
	baseURL, secret string
	http            *http.Client
	policy          SessionPolicy
}

func NewSessions(endpoint, secret string, policy SessionPolicy) (*Sessions, error) {
	addr, err := url.Parse(endpoint)
	if err != nil || (addr.Scheme != "http" && addr.Scheme != "https") || addr.Host == "" ||
		addr.User != nil || addr.RawQuery != "" || addr.Fragment != "" || len(secret) < 32 {
		return nil, errors.New("relay stats requires a private HTTP endpoint and a secret of at least 32 bytes")
	}
	return &Sessions{
		baseURL: strings.TrimRight(addr.String(), "/"),
		secret:  secret,
		http: &http.Client{
			Timeout:       4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		policy: policy,
	}, nil
}

func (s *Sessions) Run(ctx context.Context, log *logger.Logger) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := s.Reconcile(check); err != nil && ctx.Err() == nil {
				log.Warn(ctx, "relay session reconciliation failed")
			}
			cancel()
		}
	}
}

// Reconcile disconnects only sessions whose status was conclusively revoked.
// On a database error it leaves the current session alone and retries later.
func (s *Sessions) Reconcile(ctx context.Context) error {
	online, err := s.online(ctx)
	if err != nil {
		return err
	}
	var revoked []string
	var lookupErr error
	for id := range online {
		allowed, err := s.policy.SessionAllowed(ctx, id)
		if err != nil {
			lookupErr = err
			continue
		}
		if !allowed {
			revoked = append(revoked, id)
		}
	}
	if len(revoked) == 0 {
		return lookupErr
	}
	payload, err := json.Marshal(revoked)
	if err != nil {
		return err
	}
	result, err := s.request(ctx, http.MethodPost, "/kick", payload)
	if err != nil {
		return err
	}
	result.Close()
	return lookupErr
}

func (s *Sessions) OnlineCount(ctx context.Context) (int, error) {
	online, err := s.online(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, connections := range online {
		if connections > 0 {
			count += connections
		}
	}
	return count, nil
}

func (s *Sessions) online(ctx context.Context) (map[string]int, error) {
	list, err := s.request(ctx, http.MethodGet, "/online", nil)
	if err != nil {
		return nil, err
	}
	defer list.Close()
	var online map[string]int
	err = json.NewDecoder(io.LimitReader(list, 1<<20)).Decode(&online)
	return online, err
}

func (s *Sessions) request(ctx context.Context, method, path string, body []byte) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", s.secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("relay stats %s returned HTTP %d", path, resp.StatusCode)
	}
	return resp.Body, nil
}
