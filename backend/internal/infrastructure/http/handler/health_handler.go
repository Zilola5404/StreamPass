package handler

import (
	"context"
	"fmt"
	"net/http"
	"time"

	httpx "streampass/backend/internal/infrastructure/http"
)

// HealthHandler exposes GET /health for load balancer / orchestrator
// liveness probes. Deliberately has no dependencies on the database or
// Redis: it answers "is this process alive", not "are its dependencies
// healthy" — a DB outage should not make the load balancer kill every
// backend instance simultaneously.
type HealthHandler struct {
	postgres func(context.Context) error
	redis    func(context.Context) error
}

// NewHealthHandler builds the health check handler.
func NewHealthHandler(postgres, redis func(context.Context) error) *HealthHandler {
	return &HealthHandler{postgres: postgres, redis: redis}
}

// Check handles "GET /health".
func (h *HealthHandler) Check(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *HealthHandler) ready(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return h.postgres(ctx) == nil && h.redis(ctx) == nil
}

func (h *HealthHandler) Ready(w http.ResponseWriter, r *http.Request) {
	if !h.ready(r.Context()) {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (h *HealthHandler) WriteReadinessMetric(w http.ResponseWriter, r *http.Request) {
	value := 0
	if h.ready(r.Context()) {
		value = 1
	}
	_, _ = fmt.Fprintf(w, "# HELP streampass_ready 1 if PostgreSQL and Redis are available.\n# TYPE streampass_ready gauge\nstreampass_ready %d\n", value)
}
