#!/usr/bin/env bash
# Run on a tailnet client allowed to reach the gateway.
set -euo pipefail
host=apsis.ctrlplane.net
service=$(kubectl --context homelab-k3s -n apsis get service apsis-tailnet -o json)
jq -e '.spec.loadBalancerClass == "tailscale" and .spec.allocateLoadBalancerNodePorts == false' <<<"$service" >/dev/null
ip=$(jq -r '[.status.loadBalancer.ingress[]?.ip | strings | select(startswith("100."))][0] // empty' <<<"$service")
if [[ -z $ip ]]; then
  dns=$(jq -r '.status.loadBalancer.ingress[]?.hostname // empty' <<<"$service" | head -1)
  if [[ -n $dns ]]; then
    ip=$(getent ahostsv4 "$dns" | awk 'NR==1 {print $1}') || true
  fi
fi
if [[ ! $ip =~ ^100\.([0-9]{2,3})\.[0-9]{1,3}\.[0-9]{1,3}$ ]] ||
   (( 10#${BASH_REMATCH[1]} < 64 || 10#${BASH_REMATCH[1]} > 127 )); then
  echo 'No Tailscale IPv4 address yet. Check the operator, Service status and MagicDNS.' >&2
  exit 1
fi
curl --noproxy '*' --fail --silent --show-error --max-time 10 \
  --resolve "$host:443:$ip" "https://$host/api/health" |
  jq -se 'length == 1 and .[0].status == "ok"' >/dev/null
printf '%s:443\n' "$ip"
