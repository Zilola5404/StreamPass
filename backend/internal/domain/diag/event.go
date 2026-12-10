// Package diag handles anonymous routing statistics.
package diag

import (
	"context"
	"time"
)

// Sample is one technical measurement submitted after opt-in.
type Sample struct {
	RelayID   string `json:"relay_id"`
	Proto     string `json:"proto"`
	Mode      string `json:"mode"`
	Result    string `json:"result"`
	LatencyMS int    `json:"latency_ms"`
	SpeedKbps int    `json:"speed_kbps"`
}

// Bucket summarizes samples for one hour.
type Bucket struct {
	RecordedAt time.Time `json:"recorded_at"`
	Region     string    `json:"region"`
	Proto      string    `json:"proto"`
	Mode       string    `json:"mode"`
	Result     string    `json:"result"`
	Count      int64     `json:"count"`
	LatencyMS  int64     `json:"latency_ms"`
	SpeedKbps  int64     `json:"speed_kbps"`
}

type Repository interface {
	RecordBatch(ctx context.Context, hour time.Time, samples []Sample) error
	List(ctx context.Context, since time.Time, limit int) ([]Bucket, error)
	PurgeOlderThan(ctx context.Context, before time.Time) error
}
