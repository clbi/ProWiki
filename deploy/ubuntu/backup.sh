#!/usr/bin/env bash
# Backs up ProWiki's database (pg_dump, custom format) and attachments folder
# into BACKUP_DIR and deletes backups older than KEEP_DAYS. Run from cron or
# the prowiki-backup.timer systemd unit. docs/ubuntu.md, step 7.
set -euo pipefail

INSTALL_DIR=${INSTALL_DIR:-/opt/prowiki}
BACKUP_DIR=${BACKUP_DIR:-/var/backups/prowiki}
KEEP_DAYS=${KEEP_DAYS:-14}

stamp=$(date +%Y%m%d-%H%M%S)
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"
cd "$INSTALL_DIR"

docker compose exec -T postgres pg_dump -U prowiki -d prowiki --format=custom \
  > "$BACKUP_DIR/prowiki-db-$stamp.dump.partial"
mv "$BACKUP_DIR/prowiki-db-$stamp.dump.partial" "$BACKUP_DIR/prowiki-db-$stamp.dump"

if [ -d data/attachments ]; then
  tar -C data -czf "$BACKUP_DIR/prowiki-attachments-$stamp.tar.gz.partial" attachments
  mv "$BACKUP_DIR/prowiki-attachments-$stamp.tar.gz.partial" "$BACKUP_DIR/prowiki-attachments-$stamp.tar.gz"
fi

find "$BACKUP_DIR" -maxdepth 1 -name 'prowiki-*' -type f -mtime +"$KEEP_DAYS" -delete
echo "Backup done: $BACKUP_DIR/prowiki-*-$stamp.*"
