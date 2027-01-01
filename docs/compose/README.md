# Docker Compose operations

Run these commands from the repository root. The supplied database credentials and HTTP settings are for local use. Restrict network access before starting the application.

## Deployment

Requires Docker Engine and Docker Compose. Run commands from the repository root.

```sh
mkdir -p data/raw
chmod 2775 data/raw
export APSIS_DATA_GID="$(id -g)"
docker compose -f compose.yaml -f compose.scheduled.yaml up -d --build
```

Open [http://localhost:8080](http://localhost:8080), or `http://<host-LAN-IP>:8080` from another machine. The application binds all IPv4 interfaces; firewall configuration is managed separately. PostgreSQL persists in the `postgres` volume and is not exposed by the base deployment.

This command **enables upstream ingestion** using [deploy/schedules.json](../../deploy/schedules.json). For offline development, use the base Compose file alone. All deployments consume alert and raw-retention configuration from [deploy/alerts.json](../../deploy/alerts.json) and [deploy/retention.json](../../deploy/retention.json).

There are no default accounts. Email signup is off by default. Follow [administrator bootstrap and account management](../accounts/README.md) to create the first administrator. Configure HTTPS and `APSIS_AUTH_COOKIE_SECURE=true` before sharing authenticated access.

Update an existing scheduled deployment with these commands.

```sh
git pull --ff-only
docker compose -f compose.yaml -f compose.scheduled.yaml up -d --build
```

## Operations

```sh
docker compose ps
docker compose logs -f app
curl --fail http://localhost:8080/api/health
docker compose exec app apsis pull-status
docker compose exec app apsis schedule-status
docker compose exec app apsis snapshots-status
docker compose exec app apsis snapshots-prune --dry-run
```

Change deployment JSON, then recreate the application using the deployment command above. Provider failures can pause related feeds; investigate before using `apsis schedule-resume --provider NAME`. Persisted schedules, request floors and database locks protect against duplicate requests across restarts and overlapping replicas.

See [operational diagnostics](../operations/README.md) for structured ingestion logs, provider-filtered pull history and bounded HTTP error previews.

Optional [ESA DISCOS enrichment](../discos/README.md) uses a separate deployment overlay for the account token; original data stays private and object details show attributed derived physical bands.

Raw responses are archived in Git-ignored `data/raw/`; PostgreSQL retains normalized source observations and orbital history. Back up both the database and any raw captures you need to preserve. Default raw retention is 30 days for accepted captures and 14 days for rejected captures, with protected baselines and daily cleanup. See [retention and cleanup](../retention/README.md).

`docker compose down` stops the deployment while retaining the database volume. Avoid `down -v` unless you intend to delete that database.
