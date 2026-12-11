#!/usr/bin/env bash
# Encrypt latest Postgres dump and copy off-box (BL off-site follow-up).
# Usage on VPS:
#   BACKUP_ENCRYPT_KEY=... OFFSITE_SSH=user@host:/path bash scripts/backup-offsite.sh
#   # or local second path:
#   OFFSITE_DIR=/var/backups/streampass-offsite bash scripts/backup-offsite.sh
#
# Always encrypts before leaving the primary backup directory.

set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-/var/backups/streampass}"
OFFSITE_DIR="${OFFSITE_DIR:-}"
OFFSITE_SSH="${OFFSITE_SSH:-}"
KEY="${BACKUP_ENCRYPT_KEY:-}"
LOG="${BACKUP_DIR}/offsite.log"

log() { echo "[$(date -u +%Y-%m-%dT%H:%M:%SZ)] $*" | tee -a "$LOG"; }

umask 077
enc=""
cleanup() {
  local code=$?
  if [[ -n "$enc" ]]; then rm -f -- "$enc"; fi
  if (( code != 0 )); then
    logger -p daemon.err -t streampass-backup "Encrypted PostgreSQL backup failed (exit $code)" || true
  fi
}
trap cleanup EXIT

if [[ -z "$KEY" ]]; then
  log "ERROR: set BACKUP_ENCRYPT_KEY (long random string)"
  exit 1
fi
if [[ -z "$OFFSITE_DIR" && -z "$OFFSITE_SSH" ]]; then
  log "ERROR: set OFFSITE_DIR and/or OFFSITE_SSH"
  exit 1
fi

src="${BACKUP_DIR}/streampass_latest.sql.gz"
if [[ ! -f "$src" ]]; then
  log "ERROR: missing $src — run backup-postgres.sh first"
  exit 1
fi

ts="$(date -u +%Y%m%d_%H%M%S)"
enc="$(mktemp "${TMPDIR:-/tmp}/streampass-backup.XXXXXXXX")"
export BACKUP_ENCRYPT_KEY="$KEY"
openssl enc -aes-256-cbc -pbkdf2 -salt -pass env:BACKUP_ENCRYPT_KEY -in "$src" -out "$enc"
log "Encrypted $(du -h "$enc" | awk '{print $1}')"

if [[ -n "$OFFSITE_DIR" ]]; then
  mkdir -p "$OFFSITE_DIR"
  cp -f "$enc" "$OFFSITE_DIR/streampass_${ts}.sql.gz.enc"
  ln -sfn "streampass_${ts}.sql.gz.enc" "$OFFSITE_DIR/streampass_latest.sql.gz.enc"
  # retention 30d
  find "$OFFSITE_DIR" -maxdepth 1 -type f -name 'streampass_*.sql.gz.enc' -mtime +30 -delete || true
  log "Copied to OFFSITE_DIR=$OFFSITE_DIR"
fi

if [[ -n "$OFFSITE_SSH" ]]; then
  remote_host="${OFFSITE_SSH%%:*}"
  remote_path="${OFFSITE_SSH#*:}"
  if [[ ! "$remote_host" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]*@[a-zA-Z0-9][a-zA-Z0-9.-]*$ ||
        ! "$remote_path" =~ ^/[a-zA-Z0-9_./-]+$ ||
        "$remote_path/" =~ /\.\.?/ ]]; then
    log "ERROR: OFFSITE_SSH must be user@host:/absolute/path without relative components"
    exit 1
  fi
  ssh_options=(-o StrictHostKeyChecking=yes -o BatchMode=yes -o ConnectTimeout=10)
  if [[ -n "${OFFSITE_SSH_KEY:-}" ]]; then
    ssh_options+=(-o IdentitiesOnly=yes -i "$OFFSITE_SSH_KEY")
  fi
  if [[ -n "${OFFSITE_KNOWN_HOSTS:-}" ]]; then
    ssh_options+=(-o "UserKnownHostsFile=$OFFSITE_KNOWN_HOSTS")
  fi
  name="streampass_${ts}.sql.gz.enc"
  upload="${name}.$(basename "$enc").part"
  checksum="$(sha256sum "$enc")"
  checksum="${checksum%% *}"
  ssh "${ssh_options[@]}" "$remote_host" "umask 077; mkdir -p '$remote_path' && chmod 700 '$remote_path'"
  if ! scp "${ssh_options[@]}" "$enc" "$OFFSITE_SSH/$upload" ||
     ! ssh "${ssh_options[@]}" "$remote_host" \
        "cd '$remote_path' && printf '%s  %s\n' '$checksum' '$upload' | sha256sum -c - && mv -- '$upload' '$name' && ln -sfn '$name' streampass_latest.sql.gz.enc"; then
    ssh "${ssh_options[@]}" "$remote_host" "rm -f -- '$remote_path/$upload'" || true
    exit 1
  fi
  log "Uploaded to OFFSITE_SSH=$OFFSITE_SSH"
fi

log "OK offsite sync"
