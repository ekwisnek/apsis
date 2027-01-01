<picture>
  <source media="(prefers-color-scheme: dark)" srcset="web/public/brand/lockup-inverse.svg">
  <source media="(prefers-color-scheme: light)" srcset="web/public/brand/lockup-primary.svg">
  <img src="web/public/brand/lockup-primary.svg" alt="Apsis" width="280">
</picture>

**Earth-centric space situational awareness, exploration and analysis.**

[![Hosted CI](https://github.com/ekwisnek/apsis/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ekwisnek/apsis/actions/workflows/ci.yml)
[![Release image](https://github.com/ekwisnek/apsis/actions/workflows/release.yml/badge.svg)](https://github.com/ekwisnek/apsis/actions/workflows/release.yml)
[![License MIT](https://img.shields.io/badge/license-MIT-237653)](LICENSE)

[![Go 1.26](https://img.shields.io/badge/Go-1.26-245DC1?logo=go&logoColor=white)](https://go.dev/)
[![TypeScript 5.9](https://img.shields.io/badge/TypeScript-5.9-245DC1?logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![Node.js 22](https://img.shields.io/badge/Node.js-22-245DC1?logo=nodedotjs&logoColor=white)](https://nodejs.org/)
[![Vite 6](https://img.shields.io/badge/Vite-6-245DC1?logo=vite&logoColor=white)](https://vite.dev/)
[![PostgreSQL 17](https://img.shields.io/badge/PostgreSQL-17-245DC1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![Docker Compose](https://img.shields.io/badge/Docker-Compose-245DC1?logo=docker&logoColor=white)](https://docs.docker.com/compose/)

## Explore the catalog

Apsis is a self-hosted tool for exploring Earth orbits. Follow an object on the
CesiumJS globe, compare its orbital history, or find when it passes over a
location. Save the evidence behind an analysis so you can reproduce it later.

- **Browse** satellite identities, launch events and source observations.
- **Analyze** passes, regional access, close approaches and reentry predictions.
- **Investigate** changes across data updates with private saved runs, watchlists and alerts.

The Go server embeds the TypeScript frontend and serves imagery, fonts and
workers locally. Satellite.js propagates orbits in the browser. PostgreSQL
stores observations, accounts and investigations.

Results depend on source coverage and age. A close approach alone cannot
establish collision probability. Read the [methods and limitations](docs/earth-ssa/README.md).

## Try it locally

From the repository root, use Docker Engine and Docker Compose to start an
isolated demo. The build downloads dependencies. The demo uses two synthetic
objects and requires no provider accounts.

```sh
mkdir -p data/raw
chmod 2775 data/raw
export APSIS_DATA_GID="$(id -g)"
docker compose -p apsis-demo run --build --rm -d --name apsis-demo-app \
  -p 127.0.0.1:8080:8080 \
  -v "$PWD/internal/catalog/testdata:/fixtures:ro" app
docker exec apsis-demo-app apsis import --kind omm \
  --file /fixtures/omm.ndjson --source synthetic-demo
```

Open [localhost:8080](http://localhost:8080). The fixture has a fixed epoch.
For real observations, use a separate deployment and follow the
[ingestion guide](docs/ingestion/README.md).

```sh
docker stop apsis-demo-app
docker compose -p apsis-demo down
```

The demo database volume persists across restarts. Use a separate checkout
for demos if this directory already contains a live snapshot archive.

## Deploy and operate

| Task | Guide |
| --- | --- |
| Choose and verify a GHCR image by digest | [Container releases](docs/releases/README.md) |
| Enable scheduled ingestion and monitor pulls | [Docker Compose](docs/compose/README.md) |
| Configure HTTPS sessions and create an administrator | [Accounts](docs/accounts/README.md) |
| Connect restricted feeds | [Space-Track](docs/earth-ssa/README.md#space-track-ingestion) and [ESA DISCOS](docs/discos/README.md) |
| Troubleshoot providers and manage raw archives | [Diagnostics](docs/operations/README.md) and [retention](docs/retention/README.md) |

There are no default accounts. Email signup is off by default. Enable HTTPS and secure
cookies before sharing authenticated access. Keep database and raw snapshot
backups private.

## Development

Development and automated tests use local snapshots or synthetic fixtures. Base Compose startup and browser analysis do not contact upstream data providers. Explicit `apsis pull` commands and the scheduled deployment override do.

For native development, use Go 1.26+, Node.js 22 and PostgreSQL 17.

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

Database integration tests require a **disposable** database and truncate tables. Follow [testing and GitHub CI](docs/testing/README.md) for the full race, PostgreSQL, Playwright and container suites. Work on branches and submit PRs; the aggregate **CI ready** check must pass before merge. CI does not deploy to a cluster.

## Project resources

- [Documentation index](docs/README.md) and [branding guide](docs/branding/README.md)
- [Contributing](CONTRIBUTING.md) and [reporting security issues](SECURITY.md)
- [Support and data corrections](mailto:apsis_support@ctrlplane.net)

## License

Original Apsis code is available under the [MIT License](LICENSE).
Third-party dependencies, assets and provider data retain their own terms.
See [data licenses and attribution](DATA-LICENSES.md) before redistributing data.
