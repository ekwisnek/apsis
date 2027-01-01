# Apsis on homelab-k3s

Public HAProxy forwards TCP 443 unchanged to the tailnet address of
`apsis-tailnet`. Istio terminates TLS for **apsis.ctrlplane.net** and routes
to the private Apsis Service. Preserve SNI and Host. Do not send PROXY protocol.
Public DNS, HTTP redirection and edge rate limiting belong at the public proxy.
The app shares its peer login budget across requests from the gateway.

## Before rollout

- Verify the `istio` GatewayClass, CloudNativePG, NetworkPolicy enforcement,
  `local-path` storage and the production `letsencrypt` ClusterIssuer with
  Cloudflare DNS-01 access to ctrlplane.net. DNS-01 does not require public
  routing to Apsis. cert-manager issues and renews a dedicated certificate.
- Install the [Tailscale Kubernetes operator](https://tailscale.com/docs/kubernetes-operator/install-operator)
  once with your tailnet's operator credentials and tag ownership. Keep credentials
  out of Git. Limit access to the proxy device on TCP 443 to the public HAProxy
  node and authorized verification clients. Review existing broad grants.
  Without the operator the LoadBalancer stays pending. The node's own Tailscale
  address and the shared LAN gateway are unrelated to this Service.
- Use a verified [GHCR image](../../docs/releases/README.md) or build the
  Dockerfile for linux/amd64 and push to a registry the cluster can pull from. For a private registry, configure pull credentials
  in the apsis namespace before rollout. Use the registry digest.
- Plan off-node, encrypted PostgreSQL and snapshot backups and test restores
  before accepting real data. This single-node configuration has no failover or
  automated backup destination. Local PVC deletion can destroy data. Monitor
  disk usage independently of PVC requests. Review resource sizes under load.

## Tailscale operator (once per cluster)

The Helm release is separate from the app. In Tailscale Access controls, merge
these entries into the existing tagOwners map, preserving existing owners.

```json
{
  "tagOwners": {
    "tag:k8s-operator": [],
    "tag:k8s": ["tag:k8s-operator"]
  }
}
```

Under Trust credentials, create an OAuth client tagged `tag:k8s-operator`
with Write on General / Services, Devices / Core and Keys / Auth Keys.
These tags establish ownership. Configure network access separately.

For a fresh installation, run the following from the repository root.
Skip the Helm command if the release already exists. The pod waits for
the Secret until the interactive script completes credential entry.

```bash
helm install tailscale-operator tailscale-operator \
  --repo https://pkgs.tailscale.com/helmcharts --version 1.106.6 \
  --kube-context homelab-k3s --namespace tailscale --create-namespace \
  --values deploy/kubernetes/tailscale-values.yaml --wait=hookOnly
./deploy/kubernetes/tailscale-auth.sh
kubectl --context homelab-k3s -n tailscale get deployment operator
```

Verify 1/1 Ready and confirm `homelab-k3s-operator` is online in Tailscale
Machines with `tag:k8s-operator`. The script creates `operator-oauth` once.
It never replaces an existing Secret. Keep the OAuth secret out of shell
arguments, Helm values and Git. The Kubernetes API proxy stays disabled.

## Provider credentials and schedules

Prepare the ignored repository-root `.env` with `SPACE_TRACK_USERNAME`,
`SPACE_TRACK_PASSWORD` and `ESA_DISCOS_TOKEN`. The sync script uses Docker
Compose and jq to parse the file, ignores same-named shell overrides and
verifies the three values against the live Secret. Keep the file private.
Restrict Secret access and permission to create or exec into pods in this
namespace. Protect cluster datastore backups as credentials.

The app requires `apsis-providers` at startup. Only the app receives these
keys. The Secret stays outside Kustomize and is never included in rendered
YAML. To rotate credentials, update .env and run the following after rollout.
Restarting the single replica causes a brief interruption.

```bash
./deploy/kubernetes/provider-secrets.sh &&
  kubectl --context homelab-k3s -n apsis rollout restart deployment/apsis &&
  kubectl --context homelab-k3s -n apsis rollout status deployment/apsis
```

The built-in scheduler starts on deployment using [schedules.json](../schedules.json)
and [DISCOS pacing](../discos.json). Review [ingestion](../../docs/ingestion/README.md)
and [data licenses](../../DATA-LICENSES.md) before rollout. Avoid running another
scheduler with these accounts against a separate database. Check actual pull
outcomes and any provider pauses after startup.

```bash
kubectl --context homelab-k3s -n apsis exec deployment/apsis -- apsis schedule-status
kubectl --context homelab-k3s -n apsis exec deployment/apsis -- apsis pull-status
```

## Rollout

Run from the repository root with Bash. Set IMAGE to the verified
repository@sha256 digest from the release summary. The renderer rejects tags.
The Kustomize base uses a deliberately unpullable placeholder.
Skip this optional build when using GHCR releases. For a custom build, set
REPOSITORY to your registry path and use the resulting digest for IMAGE.

```bash
docker buildx build --platform linux/amd64 --push -t "${REPOSITORY:?}:$(git rev-parse --short HEAD)" .
```

```bash
set -o pipefail
k() { kubectl --context homelab-k3s -n apsis "$@"; }
kubectl --context homelab-k3s apply -f deploy/kubernetes/namespace.yaml
./deploy/kubernetes/provider-secrets.sh
deploy/kubernetes/render.sh "${IMAGE:?}" | k apply --dry-run=server --validate=strict -f -
deploy/kubernetes/render.sh "$IMAGE" | k apply -f -
k wait --for=condition=Ready cluster.postgresql.cnpg.io/apsis-db --timeout=10m
k rollout status deployment/apsis --timeout=10m
k wait --for=condition=Ready certificate/apsis --timeout=10m
k wait --for=condition=Programmed gateway.gateway.networking.k8s.io/apsis-edge --timeout=5m
k get services
deploy/kubernetes/endpoint.sh
```

Expect only `apsis-tailnet` to be a LoadBalancer. The script requires kubectl,
jq, curl and a tailnet connection with MagicDNS if status reports a hostname.
It checks the 100.64.0.0/10 range, certificate chain, hostname and database-backed
health endpoint before printing the HAProxy backend IP and port. Recheck after
proxy recreation. Test from the public node before opening traffic.

CloudNativePG generates the database password and CA. Apsis verifies the server
certificate and migrates on startup. Restart the Deployment after database
password rotation. Recreate upgrades cause downtime. Back up before migrations
and check schema compatibility before reverting an image.

## Initialize

```bash
read -r -s -p 'New administrator password: ' apsis_password
printf '\n'
printf '%s\n' "$apsis_password" | k exec -i deployment/apsis -- apsis account-bootstrap --username YOUR_USERNAME
unset apsis_password
```

See [accounts](../../docs/accounts/README.md) for recovery. The catalog starts
empty. Alerts and retention use the same files as Compose. Run approved CLI imports with
`k exec deployment/apsis -- apsis ...`.

## Optional account email

Deploy an image with [email signup and recovery](../../docs/accounts/README.md#optional-email-signup-and-password-reset)
and bootstrap the administrator first. The Deployment already enables secure
cookies. Without the optional `apsis-email` Secret, signup and email recovery
stay off. The ingestion Secret and its sync script are independent.

Allow DNS and outbound HTTPS to `api.smtp2go.com` from the app. Verify your
sender in SMTP2GO. Add these settings to the private, ignored root `.env` using
a dedicated send key. Replace the example sender and fill in the key locally.

```ini
APSIS_SELF_REGISTRATION=true
APSIS_EMAIL_FROM=accounts@example.org
APSIS_SMTP2GO_API_KEY=
```

To enable email or rotate the key, run from the repository root. The script
uses Compose and jq to sync and verify only those three settings. Kustomize
renders Secret references only. Restarting the single replica briefly interrupts
service. Environment changes take effect when the pod is replaced.

```bash
./deploy/kubernetes/email-secret.sh &&
  kubectl --context homelab-k3s -n apsis rollout restart deployment/apsis &&
  kubectl --context homelab-k3s -n apsis rollout status deployment/apsis
```

Check **Create account** and **Forgot password?** through the HTTPS gateway.
Use a controlled inbox to test resend, signup, reset and both confirmations.
Verify the old session expires. Apply public proxy rate limits because the
gateway shares the app's peer budget. After rotation, revoke the old key.

To disable both flows, remove the email settings from the local file and run
the following. Editing `.env` alone leaves the live Secret unchanged. Existing
accounts can still sign in and use administrator recovery.

```bash
kubectl --context homelab-k3s -n apsis delete secret apsis-email --ignore-not-found &&
  kubectl --context homelab-k3s -n apsis rollout restart deployment/apsis &&
  kubectl --context homelab-k3s -n apsis rollout status deployment/apsis
```
