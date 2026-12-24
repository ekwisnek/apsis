#!/usr/bin/env bash
# Sync only the three ingestion credentials, using Compose's .env syntax.
set +x
set -euo pipefail
cd "$(dirname "$0")/../.."
k() { kubectl --context homelab-k3s -n apsis "$@"; }
unset SPACE_TRACK_USERNAME SPACE_TRACK_PASSWORD ESA_DISCOS_TOKEN
if ! manifest=$(
  docker compose --env-file .env -f compose.yaml -f compose.space-track.yaml \
    -f compose.discos.yaml config --format json 2>/dev/null |
    jq -ce '.services.app.environment |
      {SPACE_TRACK_USERNAME, SPACE_TRACK_PASSWORD, ESA_DISCOS_TOKEN} |
      select(all(.[]; type == "string" and test("\\S"))) |
      {apiVersion:"v1", kind:"Secret", type:"Opaque",
       metadata:{name:"apsis-providers",namespace:"apsis"},
       data:map_values(@base64)}'
); then
  echo 'Check Docker Compose, jq and all three nonempty provider credentials in .env.' >&2
  exit 1
fi

# Server-side apply avoids a second copy in last-applied-configuration.
if ! printf '%s\n' "$manifest" |
  k apply --server-side --field-manager=apsis-providers -f - 2>/dev/null; then
  echo 'Secret sync failed. Check cluster access, apsis namespace and Secret permissions.' >&2
  exit 1
fi
if ! { printf '%s\n' "$manifest"; k get secret apsis-providers -o json; } |
  jq -se 'length == 2 and .[0].data == .[1].data' >/dev/null; then
  echo 'Provider Secret verification failed.' >&2
  exit 1
fi
echo 'Verified all three provider credentials in homelab-k3s/apsis.'
