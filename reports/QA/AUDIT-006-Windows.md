# Windows E2E report (AUDIT-WIN-001)

Generated: 2026-12-06 05:00

Host: ZILOLA | Admin: False

## Test levels (do not merge)

| Level | Check | Status | Notes |
|-------|-------|--------|-------|
| Unit | Decision/DNS matrix | PASS | go test |
| Integration | Sidecar IPC | PASS | ping cmd |
| Live Device | Wintun create | SKIPPED (need Administrator for Wintun create) | VerifyWindowsTUN.ps1 Admin |
| Browser E2E | DIRECT ya.ru/2ip | NOT RUN | manual |
| Browser E2E | RELAY youtube/github | NOT RUN | manual |
| Browser E2E | DNS HostForIP | NOT RUN | manual |
| Browser E2E | Split routing | NOT RUN | manual |
| Relay E2E | Relay down | NOT RUN | manual |
| Lifecycle | Disconnect/reconnect | NOT RUN | manual |

## Verdict

**Engineering Validation** - browser E2E NOT RUN until manual rows filled.

Reference: reports/Audit/AUDIT-WIN-001-Windows-Client.md