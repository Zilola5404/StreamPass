# StreamPass — Backup & Recovery

> Состояние внешнего резервирования проверяется отдельно для действующего VPS.

---

## Current State

| Component | Backup | Status |
|-----------|--------|--------|
| PostgreSQL | Daily gzip dumps via systemd | Active on the VPS at 03:00 UTC |
| PostgreSQL off-site | Encrypted copy to a separate server | SSH transfer and restore verified on a test fixture. Production destination pending |
| Redis | AOF on a persistent volume | Active on the VPS |
| Caddy certs | Docker volume `caddy_data` | Auto-renewed by Caddy |
| Code | Git repository | ✅ Remote on origin/main |
| .env secrets | Manual | ⚠️ Not in git (by design) |

---

## PostgreSQL Backup

### Production (Linux VPS)

The current deployment uses `streampass-postgres-backup.timer` from `infrastructure/systemd/`. It writes to `/var/backups/streampass/postgres`, retains local snapshots for 30 days and starts at 03:00 UTC. To run it on demand, use `systemctl start streampass-postgres-backup.service`. Check the service result with `journalctl -u streampass-postgres-backup.service`. Use the cron examples below for installations without the systemd timer.

```bash
# One-shot
bash scripts/backup-postgres.sh

# Install daily cron (03:00 UTC, 30-day retention)
bash scripts/install-backup-cron.sh

# Custom location / retention
BACKUP_DIR=/var/backups/streampass RETENTION_DAYS=30 bash scripts/install-backup-cron.sh
```

Artifacts:
- `$BACKUP_DIR/streampass_YYYYMMDD_HHMMSS.sql.gz`
- `$BACKUP_DIR/streampass_latest.sql.gz` (symlink)
- `$BACKUP_DIR/backup.log`

### Off-site copy (BL-035)

```bash
# Install/repair encrypted off-site cron (loads BACKUP_ENCRYPT_KEY from .env)
bash scripts/install-offsite-backup-cron.sh

# One-shot: encrypt → local mirror + scp to OFFSITE_SSH
BACKUP_ENCRYPT_KEY=... OFFSITE_DIR=/var/backups/streampass-offsite \
  OFFSITE_SSH=backup@backup.example.org:/var/backups/streampass \
  BACKUP_DIR=/var/backups/streampass/postgres \
  bash scripts/backup-offsite.sh

# From operator PC (third copy):
.\scripts\PullBackupsOffsite.ps1   # prefers STREAMPASS_SSH_KEY, else STREAMPASS_SSH_PASSWORD
.\scripts\VerifyOffsiteBackup.ps1 -SecondaryHost backup.example.org
```

On the primary `194.150.220.106`, set `OFFSITE_SSH` and `BACKUP_ENCRYPT_KEY` in a private environment file once a separate destination is approved. `OFFSITE_SSH_KEY` selects the dedicated SSH identity. `OFFSITE_KNOWN_HOSTS` can point to a file containing the secondary server's verified host key. The backup is published on the secondary only after checksum validation. Failures are also reported under `streampass-backup` in the system journal.

- Primary `194.150.220.106`: active dump at 03:00 UTC. Configure the upload after the daily snapshot once the destination is available.
- Secondary server: `/var/backups/streampass/*.sql.gz.enc`
- Operator PC: `backups/offsite/` (gitignored)

### Local / Windows

```powershell
.\scripts\Backup.ps1
.\scripts\Backup.ps1 -OutputDir .\backups -RetentionDays 30
```

### Restore

```bash
# Dry gate — requires explicit confirmation
CONFIRM=yes bash scripts/restore-postgres.sh /var/backups/streampass/streampass_latest.sql.gz
```

Restore stops `backend` + `healthmonitor`, recreates the DB, loads the dump, then starts them again.

---

## Redis Recovery

The Compose configuration enables AOF with a persistent volume. Before recreating the live Redis container, verify its current files and move them into the persistent volume.

---

## Disaster Recovery

### Scenario: VPS failure

1. Provision new VPS
2. Install Docker + Docker Compose
3. Clone repo, restore `.env`
4. Restore PostgreSQL: `CONFIRM=yes bash scripts/restore-postgres.sh <dump.sql.gz>`
5. `docker compose up -d --build`
6. Update DNS if IP changed
7. Verify `/health`
8. Re-install cron: `bash scripts/install-backup-cron.sh`

**RTO:** ~30–60 min (new VPS + restore)  
**RPO:** ≤ 24 h (daily backup at 03:00 UTC)

### Scenario: Database corruption

1. `CONFIRM=yes bash scripts/restore-postgres.sh /var/backups/streampass/streampass_latest.sql.gz`
2. Verify Admin → Users / Relays
3. Spot-check `/health`

### Scenario: Migration failure

1. Check `schema_migrations` table
2. Run corresponding `.down.sql` manually
3. Fix migration, redeploy

---

## Secrets Recovery

`.env` file is NOT in git.  
**Store securely:** password manager, encrypted backup, secret manager.  
Required secrets: `DB_PASSWORD`, `JWT_SECRET`, `ADMIN_API_KEY`, `YOOKASSA_*`

---

## Client Data

| Data | Storage | Backup |
|------|---------|--------|
| Auth tokens | SharedPreferences (device) | User re-login |
| Settings | SharedPreferences + native | Lost on uninstall |
| Exclusions | Local + synced (BL-014) | Server is source of truth |

---

## Recommendations (next)

1. Off-site copy of `$BACKUP_DIR` (S3 / second VPS) — not yet automated
2. Monthly restore drill
3. Enable Redis persistence when session durability matters
4. Encrypted off-box copy of `.env`
