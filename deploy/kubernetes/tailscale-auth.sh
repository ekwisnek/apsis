#!/usr/bin/env bash
# Create the operator's first OAuth Secret without placing credentials in
# Helm release history, command arguments, environment variables or files.
set +x
set -euo pipefail
k() { kubectl --context homelab-k3s -n tailscale "$@"; }
if [[ -n $(k get secret operator-oauth --ignore-not-found -o name) ]]; then
  echo 'operator-oauth already exists. Leaving it unchanged.' >&2
  exit 1
fi
read -rsp 'Tailscale OAuth client ID: ' client_id
printf '\n'
read -rsp 'Tailscale OAuth client secret: ' client_secret
printf '\n'
[[ -n $client_id && -n $client_secret ]] || exit 1
printf 'client_id=%s\nclient_secret=%s\n' "$client_id" "$client_secret" |
  k create secret generic operator-oauth --from-env-file=/dev/stdin
unset client_id client_secret
k rollout status deployment/operator --timeout=180s
