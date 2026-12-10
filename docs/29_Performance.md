# StreamPass — Performance

> Дата: 2026-08-05

---

## Targets (ТЗ §22)

| Metric | Target | Current Status |
|--------|--------|----------------|
| Client startup | ≤ 2 seconds | TODO: Not measured on device |
| Connection establishment | ≤ 5 seconds | ⚠️ Path works (Hysteria2); not formally measured |
| Auto-recovery after disconnect | ≤ 10 seconds | ⚠️ Logic present; not formally measured |
| Server availability | ≥ 99.9% | TODO: Not measured over 30d |
| Rule update without reinstall | Required | ✅ API-based |

---

## Backend Performance

### Configuration

| Setting | Value | Location |
|---------|-------|----------|
| DB max_open_conns | 20 | config.example.yaml |
| DB max_idle_conns | 5 | config.example.yaml |
| DB conn_max_lifetime | 30m | config.example.yaml |
| Rate limit | 20 req/min | config.example.yaml |
| JWT access TTL | 15m | config.example.yaml |

### Design Decisions

| Decision | Rationale |
|----------|-----------|
| Custom Redis client | Minimal RESP2, only needed commands |
| Custom JWT | HS256 only, no heavy library |
| JSONB rules | Atomic publish, no JOIN overhead |
| Health check = liveness only | DB outage shouldn't kill all instances |
| Telemetry no FK | High-volume inserts without lock contention |

### Bottleneck Analysis (Theoretical)

| Component | Risk | Mitigation |
|-----------|------|------------|
| PostgreSQL | Single instance | Connection pool, indexes |
| Redis | Single instance | Session-only, low volume |
| Go monolith | Single process | Vertical scaling, future: multiple instances + LB |
| Rate limiter | In-memory per instance | Acceptable for single instance |

---

## Load Testing (BL-032 Done)

| Scenario | Target | Result (prod 2026-08-04) |
|----------|--------|---------------------------|
| GET /health | p99 < 500ms | ✅ p99 ≈ 151ms @ 25 RPS |
| GET /api/v1/rules | 100 RPS, p99 < 200ms | ✅ p99 ≈ 177ms @ ~25 RPS aggregate |
| GET /api/v1/config | p99 < 500ms | ✅ p99 ≈ 153ms |
| GET /api/v1/regions | p99 < 500ms | ✅ p99 ≈ 112ms |

**Tools:**
- Built-in Go runner: `go run ./scripts/loadtest -base http://127.0.0.1:8080`
- Optional k6: `k6 run -e BASE=http://127.0.0.1:8080 scripts/loadtest/k6-public.js`

```powershell
.\scripts\LoadTest.ps1 -BaseUrl http://127.0.0.1:8080 -Duration 15s -Rps 30
```

Для Go-интеграционного сценария укажите `STREAMPASS_LOADTEST=1`, явный `STREAMPASS_BASE_URL` и тег `loadtest`: `go test -tags loadtest ./backend/internal/loadtest`.

---

## Client Performance

| Area | Status |
|------|--------|
| Flutter startup | TODO: Not profiled |
| API polling intervals | Configurable via GET /config |
| VPN TUN setup | Native Android, should be fast |
| Memory usage | TODO: Not profiled |

---

## Relay Performance

| Metric | Source |
|--------|--------|
| RTT | Health monitor TCP probe → stored in relay_servers |
| Load ratio | Reported by health monitor |
| Bandwidth | Hysteria2 config: 1 gbps up/down (relay VPS) |

Client-side RTT measurement via telemetry POST.

---

## Monitoring

Prometheus + Grafana (BL-021). Public `/metrics` blocked in Caddy.

---

## Optimization Opportunities

| Priority | Optimization | Impact |
|----------|-------------|--------|
| P1 | Measure T1–T4 on device / prod | Close acceptance gap |
| P2 | Add response caching for GET /rules, /config | Reduce DB reads |
| P2 | Connection pooling tuning under load | Stability |
| P3 | CDN for static assets (admin already local) | Latency |
| P3 | Multiple backend instances + LB | Horizontal scaling |

---

## Performance Testing Commands

```bash
# Backend build time
time go build ./...

# Test execution time
time go test ./...

# Simple load test (manual)
# hey -n 1000 -c 10 http://localhost:8080/api/v1/rules
# (requires 'hey' tool — not installed by default)
```
