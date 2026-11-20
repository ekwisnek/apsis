<picture>
  <source media="(prefers-color-scheme: dark)" srcset="web/public/brand/lockup-inverse.svg">
  <source media="(prefers-color-scheme: light)" srcset="web/public/brand/lockup-primary.svg">
  <img src="web/public/brand/lockup-primary.svg" alt="Apsis" width="280">
</picture>

**Earth-centric space situational awareness, exploration and analysis.**

[![CI](https://github.com/ekwisnek/apsis/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ekwisnek/apsis/actions/workflows/ci.yml)
[![Go 1.24](https://img.shields.io/badge/Go-1.24-245DC1?logo=go&logoColor=white)](https://go.dev/)
[![TypeScript 5.9](https://img.shields.io/badge/TypeScript-5.9-245DC1?logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![Node.js 22](https://img.shields.io/badge/Node.js-22-245DC1?logo=nodedotjs&logoColor=white)](https://nodejs.org/)
[![Vite 6](https://img.shields.io/badge/Vite-6-245DC1?logo=vite&logoColor=white)](https://vite.dev/)
[![PostgreSQL 17](https://img.shields.io/badge/PostgreSQL-17-245DC1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![Docker Compose](https://img.shields.io/badge/Docker-Compose-245DC1?logo=docker&logoColor=white)](https://docs.docker.com/compose/)

## Overview

Apsis combines a moving orbital catalog with source-backed analysis and private investigations. Explore objects on a CesiumJS globe, inspect retained orbital history and enrichment, compare GP and SupGP solutions, and study passes, regional access, close approaches, launches and lifecycle events. Signed-in analysts can save investigations, places, regions, watchlists and in-app alerts.

One Go executable serves the API and embedded Vite/TypeScript browser assets. Satellite.js propagates elements in browser workers. Docker Compose runs one application container and one PostgreSQL container. Browser assets, Earth imagery, fonts and workers are served by Apsis.

Results are exploratory and depend on source coverage, age and quality. GP screening does not establish covariance-based collision probability. Space-Track reentry predictions, GP, SATCAT, and targeted GP history are available with opt-in ingestion. See [analysis methods and limitations](docs/earth-ssa/README.md).

## Deployment

Requires Docker Engine and Docker Compose. Run commands from the repository root:

```sh
mkdir -p data/raw
chmod 2775 data/raw
export APSIS_DATA_GID="$(id -g)"
docker compose -f compose.yaml -f compose.scheduled.yaml up -d --build
```

Open [http://localhost:8080](http://localhost:8080), or `http://<host-LAN-IP>:8080` from another machine. The application binds all IPv4 interfaces; firewall configuration is managed separately. PostgreSQL persists in the `postgres` volume and is not exposed by the base deployment.

This command **enables upstream ingestion** using [deploy/schedules.json](deploy/schedules.json). For offline development, use the base Compose file alone, as shown below. All deployments consume alert and raw-retention configuration from [deploy/alerts.json](deploy/alerts.json) and [deploy/retention.json](deploy/retention.json).

There are no default accounts or open registration. Follow [administrator bootstrap and account management](docs/accounts/README.md) to create the first administrator. Configure HTTPS and `APSIS_AUTH_COOKIE_SECURE=true` before sharing authenticated access.

To update an existing scheduled deployment:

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

See [operational diagnostics](docs/operations/README.md) for structured ingestion logs, provider-filtered pull history and bounded HTTP error previews.

Optional [ESA DISCOS enrichment](docs/discos/README.md) uses a separate deployment overlay for the account token; original data stays private and object details show attributed derived physical bands.

Raw responses are archived in Git-ignored `data/raw/`; PostgreSQL retains normalized source observations and orbital history. Back up both the database and any raw captures you need to preserve. Default raw retention is 30 days for accepted captures and 14 days for rejected captures, with protected baselines and daily cleanup. See [retention and cleanup](docs/retention/README.md).

`docker compose down` stops the deployment while retaining the database volume. Avoid `down -v` unless you intend to delete that database.

## Development

Development and automated tests use local snapshots or synthetic fixtures. Base Compose startup and browser analysis do not contact upstream data providers. Explicit `apsis pull` commands and the scheduled deployment override do.

For a containerized offline instance:

```sh
docker compose up -d --build
docker compose exec app apsis import --kind omm \
  --file /data/catalog.ndjson --source snapshot-gp
```

Place your OMM snapshot at `data/catalog.ndjson` first. To replay an existing raw archive without network access, use `docker compose exec app apsis seed`. See [import formats and provenance](docs/ingestion/README.md) and [snapshots and offline seeding](docs/snapshots/README.md).

For native development, use Go 1.24+, Node.js 22 and PostgreSQL 17:

```sh
docker compose -f compose.yaml -f compose.dev.yaml up -d db
npm --prefix web ci
npm --prefix web run build
APSIS_AUTH_COOKIE_SECURE=false \
  DATABASE_URL='postgres://apsis:apsis@localhost:5432/apsis?sslmode=disable' \
  go run ./cmd/apsis serve
```

Build browser assets before compiling Go; `internal/server/dist` is embedded into the executable. Run `npm --prefix web run dev` for Vite with `/api` proxied to the Go server on port 8080. The development Compose override exposes PostgreSQL only on loopback port 5432. Use a separate Compose project when running development alongside another deployment.

```sh
npm --prefix web run typecheck
npm --prefix web test
npm --prefix web run build
go vet ./...
go test ./...
```

Database integration tests require a **disposable** database and truncate tables. Follow [testing and GitHub CI](docs/testing/README.md) for the full race, PostgreSQL, Playwright and container suites. Work on branches and submit PRs; the aggregate **CI ready** check must pass before merge. CI does not deploy.

## Documentation

The [documentation index](docs/README.md) links to task-specific READMEs for ingestion, analysis, investigations, accounts, alerts, API usage and operations. The [Reference branding guide](docs/branding/README.md) describes the selected identity and production artwork.

Provider attribution and data reuse: [data licenses](DATA-LICENSES.md).

Support and data corrections: [apsis_support@ctrlplane.net](mailto:apsis_support@ctrlplane.net).
