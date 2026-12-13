#!/bin/sh
# Pulls new images and recreates only the containers whose image changed.
# Run by prowiki-update.timer. docs/proxmox.md, "Automatiska uppdateringar".
set -eu
cd "${INSTALL_DIR:-/opt/prowiki}"
docker compose pull --quiet
docker compose up -d --remove-orphans
docker image prune -f >/dev/null
