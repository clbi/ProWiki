#!/bin/bash
# Runs ProWiki as an OCI image directly in an LXC on a Proxmox VE 9.1+ host
# (application containers, tech preview), and keeps it on the newest image.
#
# Each run asks the registry for the image digest. When it changed (or the
# container is missing), it pulls the image as a container template,
# destroys the old container and creates a new one with the same id, network
# address, bind mount and environment. Data lives in the database and in
# DATA_DIR on the host, so nothing is lost.
#
# Usage: prowiki-oci.sh [--force]    (settings in $CONFIG, oci.conf.example)
# Run by prowiki-oci.timer. Guide (Swedish): docs/proxmox.md.
set -euo pipefail

CONFIG=${CONFIG:-/etc/prowiki/oci.conf}
STATE_DIR=${STATE_DIR:-/var/lib/prowiki-oci}

log() { echo "prowiki-oci: $*"; }
die() { echo "prowiki-oci: $*" >&2; exit 1; }

[ -r "$CONFIG" ] || die "missing $CONFIG (copy oci.conf.example)"
# shellcheck source=/dev/null
. "$CONFIG"
: "${CTID:?} ${IMAGE:?} ${TEMPLATE_STORAGE:?} ${ROOTFS_STORAGE:?} ${BRIDGE:?} ${ENV_FILE:?}"
CT_HOSTNAME=${CT_HOSTNAME:-prowiki}
ROOTFS_SIZE_GB=${ROOTFS_SIZE_GB:-2}
CORES=${CORES:-2}
MEMORY_MB=${MEMORY_MB:-1024}
IP=${IP:-dhcp}
[ -r "$ENV_FILE" ] || die "missing $ENV_FILE (copy prowiki.env.example)"
command -v skopeo > /dev/null || die "skopeo is missing: apt install skopeo"

force=0
[ "${1:-}" = "--force" ] && force=1
node=$(hostname)
mkdir -p "$STATE_DIR"

exists=0
if pct config "$CTID" > /dev/null 2>&1; then
  exists=1
  # Never destroy a container that is not ours.
  pct config "$CTID" | grep -qx "hostname: $CT_HOSTNAME" \
    || die "container $CTID exists but its hostname is not $CT_HOSTNAME; pick another CTID"
fi

digest=$(skopeo inspect --no-tags --format '{{.Digest}}' "docker://$IMAGE")
last=$(cat "$STATE_DIR/digest" 2> /dev/null || true)
if [ "$force" = 0 ] && [ "$exists" = 1 ] && [ "$digest" = "$last" ]; then
  if ! pct status "$CTID" | grep -q running; then
    log "image unchanged, starting $CTID"
    pct start "$CTID"
  fi
  exit 0
fi
log "deploying $IMAGE ($digest)"

# Pull the image as a container template, replacing the previous pull.
name=${IMAGE##*/}
name=${name%%[:@]*}
list_templates() {
  pveam list "$TEMPLATE_STORAGE" | awk -v n="$name" 'index($1, "vztmpl/") && index($1, n "_") { print $1 }'
}
for old in $(list_templates); do
  pveam remove "$old"
done
out=$(pvesh create "/nodes/$node/storage/$TEMPLATE_STORAGE/oci-registry-pull" --reference "$IMAGE" 2>&1) \
  || die "pull failed: $out"
upid=$(grep -o 'UPID:[^ "]*' <<< "$out" | head -n1 || true)
if [ -n "$upid" ]; then
  for _ in $(seq 1 180); do
    status=$(pvesh get "/nodes/$node/tasks/$upid/status" --output-format json)
    grep -q '"status":"stopped"' <<< "$status" && break
    sleep 2
  done
  grep -q '"exitstatus":"OK"' <<< "$status" || die "pull task failed: $status"
fi
template=$(list_templates | tail -n1)
[ -n "$template" ] || die "pulled image not found on $TEMPLATE_STORAGE"

if [ "$exists" = 1 ]; then
  log "replacing container $CTID"
  pct stop "$CTID" > /dev/null 2>&1 || true
  pct destroy "$CTID"
fi

net="name=eth0,bridge=$BRIDGE,ip=$IP"
[ -n "${HWADDR:-}" ] && net="$net,hwaddr=$HWADDR"
[ -n "${GATEWAY:-}" ] && net="$net,gw=$GATEWAY"
args=(--hostname "$CT_HOSTNAME" --cores "$CORES" --memory "$MEMORY_MB"
  --rootfs "$ROOTFS_STORAGE:$ROOTFS_SIZE_GB" --net0 "$net"
  --unprivileged 1 --onboot 1)
if [ -n "${DATA_DIR:-}" ]; then
  # ProWiki runs as uid 65532, which is 165532 on the host in an
  # unprivileged container.
  install -d -m 750 -o 165532 -g 165532 "$DATA_DIR"
  args+=(--mp0 "$DATA_DIR,mp=/data")
fi
pct create "$CTID" "$template" "${args[@]}"

# Environment: one lxc.environment.runtime line per KEY=value.
conf=${PVE_LXC_DIR:-/etc/pve/lxc}/$CTID.conf
while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in '' | '#'*) continue ;; esac
  [ -n "${line#*=}" ] || continue # KEY= with no value; base64 values may end in =
  printf 'lxc.environment.runtime: %s\n' "$line"
done < "$ENV_FILE" >> "$conf"

pct start "$CTID"
echo "$digest" > "$STATE_DIR/digest"

# Wait until ProWiki answers /readyz (migrations run at start).
for _ in $(seq 1 60); do
  addr=$(lxc-info -n "$CTID" -iH 2> /dev/null | grep -v ':' | head -n1 || true)
  if [ -n "$addr" ] && curl -fsS -m 3 "http://$addr:8080/readyz" > /dev/null 2>&1; then
    log "ProWiki is up at http://$addr:8080"
    exit 0
  fi
  sleep 5
done
die "ProWiki did not answer /readyz within 5 minutes; check the console of container $CTID in the web interface"
