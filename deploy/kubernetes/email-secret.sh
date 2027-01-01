#!/usr/bin/env bash
# Sync only account email settings. Keep credentials out of arguments and logs.
set +x
set -euo pipefail
cd "$(dirname "$0")/../.."
k() { kubectl --context homelab-k3s -n apsis "$@"; }
unset APSIS_SELF_REGISTRATION APSIS_EMAIL_FROM APSIS_SMTP2GO_API_KEY
if ! manifest=$(
  docker compose --env-file .env -f compose.yaml config --format json 2>/dev/null |
    jq -ce '.services.app.environment |
      {APSIS_SELF_REGISTRATION, APSIS_EMAIL_FROM, APSIS_SMTP2GO_API_KEY} |
      select(.APSIS_SELF_REGISTRATION == "true" and
             (.APSIS_EMAIL_FROM | test("^[^@[:space:]]+@[^@[:space:]]+$")) and
             (.APSIS_SMTP2GO_API_KEY | test("\\S"))) |
      {apiVersion:"v1", kind:"Secret", type:"Opaque",
       metadata:{name:"apsis-email",namespace:"apsis"},
       data:map_values(@base64)}' 2>/dev/null
); then
  echo 'Check Docker Compose, jq and .env. Set APSIS_SELF_REGISTRATION=true, APSIS_EMAIL_FROM and APSIS_SMTP2GO_API_KEY.' >&2
  exit 1
fi

if ! printf '%s\n' "$manifest" |
  k apply --server-side --field-manager=apsis-email -f - 2>/dev/null; then
  echo 'Email Secret sync failed. Check cluster access, apsis namespace and Secret permissions.' >&2
  exit 1
fi
if ! { printf '%s\n' "$manifest"; k get secret apsis-email -o json; } |
  jq -se 'length == 2 and .[0].data == .[1].data' >/dev/null; then
  echo 'Email Secret verification failed.' >&2
  exit 1
fi
echo 'Verified account email settings in homelab-k3s/apsis. Restart the Deployment to load them.'
