#!/usr/bin/env bash
# Keeps one approved release on a channel and withdraws every other approved
# one there, so the store never offers an older version again. The version to
# keep must be this checkout's manifest version: the server would otherwise
# also accept an OLD version and withdraw the newest.
#
# Environment: MARKETPLACE_BASE_URL, LISTING_ID, KEEP_VERSION, REASON,
#   MARKETPLACE_ADMIN_TOKEN (or MARKETPLACE_UPLOAD_TOKEN), CHANNEL (stable).
set -euo pipefail
cd "$(dirname "$0")/.."

: "${MARKETPLACE_BASE_URL:?MARKETPLACE_BASE_URL is required}"
: "${LISTING_ID:?LISTING_ID is required}"
: "${KEEP_VERSION:?KEEP_VERSION is required}"
: "${REASON:?REASON is required}"
CHANNEL=${CHANNEL:-stable}
[[ "$LISTING_ID" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || { echo "ERROR: LISTING_ID is not a UUID" >&2; exit 1; }
current=$(python3 -c "import json;print(json.load(open('manifest.json'))['version'])")
[ "$KEEP_VERSION" = "$current" ] || { echo "ERROR: KEEP_VERSION ${KEEP_VERSION} is not the current version ${current}" >&2; exit 1; }
TOKEN="${MARKETPLACE_ADMIN_TOKEN:-${MARKETPLACE_UPLOAD_TOKEN:-}}"
[ -n "$TOKEN" ] || { echo "ERROR: no marketplace token" >&2; exit 1; }

echo "==> Keeping ${KEEP_VERSION} on ${CHANNEL}, withdrawing every other approved release of ${LISTING_ID}"
curl --silent --show-error --fail-with-body --header "Authorization: Bearer ${TOKEN}" \
  -X POST "${MARKETPLACE_BASE_URL%/}/ui/api/vendor/releases/${LISTING_ID}/rollback" \
  --data-urlencode "channel=${CHANNEL}" \
  --data-urlencode "to_version=${KEEP_VERSION}" \
  --data-urlencode "reason=${REASON}"
echo ""
