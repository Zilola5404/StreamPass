package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"streampass/backend/internal/domain/diag"
	apperrors "streampass/shared/errors"
)

type DiagRepository struct {
	db *sql.DB
}

func NewDiagRepository(db *sql.DB) *DiagRepository {
	return &DiagRepository{db: db}
}

func (r *DiagRepository) RecordBatch(ctx context.Context, hour time.Time, samples []diag.Sample) error {
	payload, err := json.Marshal(samples)
	if err != nil {
		return err
	}
	// Resolve only configured relay IDs/hosts. Arbitrary client labels are never stored.
	const q = `
  INSERT INTO diag_hourly (bucket, region, proto, mode, result, samples, latency_sum, speed_sum)
  SELECT $1, COALESCE(relay.region, ''), s.proto, s.mode, s.result,
         COUNT(*), SUM(s.latency_ms), SUM(s.speed_kbps)
  FROM jsonb_to_recordset($2::jsonb) AS s(relay_id text, proto text, mode text, result text, latency_ms int, speed_kbps int)
  LEFT JOIN LATERAL (
    SELECT region FROM relay_servers
    WHERE s.relay_id <> '' AND (id = s.relay_id OR host = s.relay_id)
    ORDER BY (id = s.relay_id) DESC, id LIMIT 1
  ) AS relay ON true
  GROUP BY 2, 3, 4, 5
  ORDER BY 2, 3, 4, 5
  ON CONFLICT (bucket, region, proto, mode, result) DO UPDATE SET
    samples = diag_hourly.samples + EXCLUDED.samples,
    latency_sum = diag_hourly.latency_sum + EXCLUDED.latency_sum,
    speed_sum = diag_hourly.speed_sum + EXCLUDED.speed_sum`
	if _, err := r.db.ExecContext(ctx, q, hour, string(payload)); err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to aggregate diagnostics", err)
	}
	return nil
}

func (r *DiagRepository) List(ctx context.Context, since time.Time, limit int) ([]diag.Bucket, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `
  SELECT bucket, region, proto, mode, result, samples, latency_sum / samples, speed_sum / samples
  FROM diag_hourly WHERE bucket >= $1
  ORDER BY bucket DESC, samples DESC, region, proto, mode, result LIMIT $2`, since, limit)
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to list diagnostics", err)
	}
	defer rows.Close()
	out := []diag.Bucket{}
	for rows.Next() {
		var b diag.Bucket
		if err := rows.Scan(&b.RecordedAt, &b.Region, &b.Proto, &b.Mode, &b.Result, &b.Count, &b.LatencyMS, &b.SpeedKbps); err != nil {
			return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan diagnostics", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to iterate diagnostics", err)
	}
	return out, nil
}

func (r *DiagRepository) PurgeOlderThan(ctx context.Context, before time.Time) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM diag_hourly WHERE bucket < $1", before)
	return err
}
