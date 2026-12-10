package diagsvc

import (
	"context"
	"slices"
	"strings"
	"time"

	"streampass/backend/internal/domain/diag"
	apperrors "streampass/shared/errors"
	"streampass/shared/logger"
)

const retention = 7 * 24 * time.Hour

type Clock interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

type Service struct {
	repo  diag.Repository
	clock Clock
	log   *logger.Logger
}

func NewService(repo diag.Repository, clock Clock, log *logger.Logger) *Service {
	return &Service{repo: repo, clock: clock, log: log.With("diag_service")}
}

// RecordBatch accepts bounded measurements; only predefined dimensions are stored.
func (s *Service) RecordBatch(ctx context.Context, samples []diag.Sample) error {
	if len(samples) == 0 {
		return nil
	}
	if len(samples) > 100 {
		return apperrors.New(apperrors.CodeInvalidInput, "diag batch too large")
	}
	for i := range samples {
		e := &samples[i]
		e.Proto = dimension(strings.ToLower(e.Proto), "tcp", "udp", "dns", "vpn")
		e.Mode = dimension(strings.ToUpper(e.Mode), "DIRECT", "RELAY", "FALLBACK", "DNS", "DOH", "DROP")
		e.Result = dimension(strings.ToLower(e.Result), "ok", "fail", "timeout", "drop", "slow", "xfer")
		e.LatencyMS = min(max(e.LatencyMS, 0), 3600000)
		e.SpeedKbps = min(max(e.SpeedKbps, 0), 10000000)
		if len(e.RelayID) > 253 || strings.ContainsRune(e.RelayID, 0) {
			e.RelayID = ""
		}
	}
	return s.repo.RecordBatch(ctx, s.clock.Now().UTC().Truncate(time.Hour), samples)
}

func dimension(value string, allowed ...string) string {
	if slices.Contains(allowed, value) {
		return value
	}
	return "unknown"
}

func (s *Service) List(ctx context.Context, limit int) ([]diag.Bucket, error) {
	return s.repo.List(ctx, s.clock.Now().UTC().Add(-retention), limit)
}

func (s *Service) RunRetention(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := s.repo.PurgeOlderThan(cleanup, s.clock.Now().UTC().Add(-retention)); err != nil && ctx.Err() == nil {
			s.log.Error(ctx, err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
