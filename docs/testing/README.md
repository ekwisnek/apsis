# Testing and GitHub CI

Apsis uses Go's test runner for backend behavior, Node's test runner for the
existing browser calculation/validation assertion suites, and Playwright Test
for named end-to-end scenarios. CI tests use synthetic fixtures and disposable
PostgreSQL databases; they require no upstream-provider credentials or production
snapshots. Installing tools/dependencies can use the internet. Application test
runs never fetch provider data.

## GitHub-hosted checks

[.github/workflows/ci.yml](../../.github/workflows/ci.yml) runs on pushes to `main`
and `ci/**`, all pull requests, and manual workflow dispatch. It uses hosted
Ubuntu 24.04 runners, Node 22, Go 1.24 and PostgreSQL 17, matching deployment's
language/database major versions.

| Check | Coverage |
| --- | --- |
| Browser checks | Application/test TypeScript checks, five calculation/validation suites under Node's test runner, production Vite build |
| Go and PostgreSQL | `go vet`, race-enabled Go unit/integration tests, coverage report, embedded Go executable build |
| Chromium integration | Real embedded executable and seeded PostgreSQL; anonymous access boundaries, login/profile/admin navigation/logout, moving catalog, orbit visibility, the Investigations tab, private saves/conflicts and ad-hoc capture into saved work, history capture/export/reproduction, themes/mobile and public pages |
| Docker packaging | Production Dockerfile build; non-root executable, actual PostgreSQL fixture import, embedded HTML, health and catalog responses on an internal Docker network |
| CI ready | Always evaluates all four preceding job results; fails if any failed, was canceled, or was skipped |

The workflow has read-only repository permissions, disables persisted checkout
credentials, pins actions to commit hashes, and cancels superseded runs. It does
not deploy, publish images, change branch protection, or need repository secrets.
PR code runs through `pull_request`, never `pull_request_target`.

**Future branch protection:** select the check named **CI ready** after its first
successful hosted run. Keep that job name stable. The underlying jobs may evolve
without changing the required check. No protection rule is created automatically.
Commit and push the workflow to activate hosted execution; local validation is
not evidence of a completed GitHub-hosted run. Fork PRs may require approval under
the repository's GitHub Actions settings. Hosted runner availability/billing is
managed in those settings, independently of this workflow.

Artifacts are retained for seven days: Go logs/coverage, Playwright HTML/JUnit
reports and failure traces/screenshots/videos, server logs, and container check
outputs. Browser build assets and the test executable pass between jobs as
artifacts from the same workflow run. PostgreSQL is fresh in each test job, and
backend tests use `-p 1` because existing catalog tests truncate shared tables.
No arbitrary coverage percentage gate is imposed at this stage; coverage is
reported so thresholds can be chosen after measuring useful behavior coverage.

## Browser calculations and build

From the repository root, using Node 22:

```sh
npm --prefix web ci
npm --prefix web run typecheck
npm --prefix web test
npm --prefix web run build
```

`npm test` uses Node's test runner to run the existing analysis calculations,
orbit classification, SSA calculations, and investigation validation files.
These contain assertion groups for orbital geometry, temporal boundaries,
source evidence, invalid inputs and reproduction. No database or browser is
needed. `npm run build` builds assets into `internal/server/dist/` before Go
compiles them into the executable.

## Disposable PostgreSQL

Use the dedicated test Compose file by itself. It has no application service,
raw-data mounts, deployment schedule or persistent volume:

```sh
docker compose -p apsis-tests -f compose.test.yaml up -d --wait
export APSIS_TEST_DATABASE_URL='postgres://apsis_test:apsis_test@127.0.0.1:55432/apsis_test?sslmode=disable'
bash scripts/test-backend.sh
```

This command requires Go, a C compiler for the race detector, and Node. It runs
`go test -race -count=1 -p 1` and writes logs/coverage under `test-results/`.
Change loopback port 55432 using `APSIS_TEST_DB_PORT` if needed.

The shared database guard requires a database name ending in `_test` and never
falls back to `DATABASE_URL`. This is an additional guard, not permission to use
an existing database: integration tests truncate tables. Only use a disposable
database. Calling `go test ./...` without `APSIS_TEST_DATABASE_URL` still skips
existing integration tests; the CI wrapper requires it so CI cannot silently
skip them.

## Playwright end-to-end suite

Build the browser and Go binary, install the pinned browser, and create a separate
empty database in the same disposable PostgreSQL service:

```sh
npm --prefix web run build
mkdir -p bin
go build -o bin/apsis-test ./cmd/apsis
cd web
npx playwright install --with-deps chromium
cd ..
docker compose -p apsis-tests -f compose.test.yaml exec -T db createdb -U apsis_test apsis_e2e_test
export APSIS_TEST_DATABASE_URL='postgres://apsis_test:apsis_test@127.0.0.1:55432/apsis_e2e_test?sslmode=disable'
npm --prefix web run test:e2e
```

Playwright starts `scripts/test-server.cjs`, which provisions a synthetic
administrator and imports committed OMM/SATCAT/GCAT fixtures. It clears ingestion
schedule, retention-policy and archive environment settings before invoking the
app. The test server binds loopback port 18080, independently of deployment's
8080; override it with `APSIS_TEST_PORT`. Use `APSIS_TEST_BINARY` for another
compiled binary. Reusing an existing server is disabled, and bootstrap rejects
any existing account. Recreate the disposable E2E database before every full run:

```sh
docker compose -p apsis-tests -f compose.test.yaml exec -T db dropdb -U apsis_test --force apsis_e2e_test
docker compose -p apsis-tests -f compose.test.yaml exec -T db createdb -U apsis_test apsis_e2e_test
npm --prefix web run test:e2e
```

Tests run one worker without automatic retries. Each test gets a fresh browser
context. Setup writes synthetic OMM copies with epochs anchored to the run's
start time, preserving the relative history dates and original committed fixtures.
This keeps propagation fresh while retaining native browser animation timing;
numerical calculation tests continue to use fixed inputs. An automatic fixture blocks and
fails external HTTP requests and uncaught page errors. Application data comes
from the real test server/database, not mocked catalog routes. Chromium uses
software WebGL, so hosted runners do not need a GPU.

Inspect reports and traces locally:

```sh
npm --prefix web run test:e2e:report
cd web
npx playwright show-trace test-results/browser/TEST-DIRECTORY/trace.zip
```

The older `web/scripts/*-smoke.cjs` feature-specific scripts remain available for
manual checks. They are not all migrated into the hosted suite yet. The new
Playwright foundation is the place to add isolated scenarios as features grow;
CI does not claim exhaustive browser coverage of all sixteen analysis tools.

## Container check and cleanup

```sh
docker build -t apsis:ci .
bash scripts/test-container.sh
docker compose -p apsis-tests -f compose.test.yaml down
```

The container check requires Docker and Node. It creates uniquely named
containers, a temporary PostgreSQL filesystem and an internal network, exercises
the actual image, and removes its resources on exit. No deployment Compose
configuration or existing database is used. Set `APSIS_TEST_IMAGE` to test an
already-built image. Generated reports, binaries and test databases stay out of
Git; test PostgreSQL data disappears when its container is removed.

Sources: [GitHub PostgreSQL services](https://docs.github.com/en/actions/tutorials/use-containerized-services/create-postgresql-service-containers),
[Playwright CI](https://playwright.dev/docs/ci),
[Playwright web server lifecycle](https://playwright.dev/docs/test-webserver).

Saved-location coverage includes private library lifecycle, owner isolation, geometry validation, stale edits, analysis reuse without changing captured evidence, and session changes during delayed requests. See [saved locations](../saved-locations/README.md).

Monitoring tests cover PostgreSQL baseline/transition processing, duplicate suppression, concurrent workers, report-update semantics, retained evidence, private watchlist/rule APIs, read/acknowledgment, and offline browser workflows. Browser monitoring fixtures invoke `alerts-run-once` only against the disposable test database; automatic workers remain disabled in the test server.

Cross-run comparison coverage includes portable evidence identities, full-content checks independent of claimed hashes, metric/context compatibility, duplicate and truncated result rows, bounded previews, frozen saved-work comparisons without source reads/writes, cancellation, and late-worker isolation at logout. See [comparison methods](../run-comparisons/README.md).

Feature suites can use the worker-scoped provisioning administrator to create dedicated analyst fixtures through normal account/password APIs. This avoids exhausting the real per-user login budget as coverage grows; production authentication limits remain unchanged.

## Additional smoke tools

The `web/scripts/browser-smoke.cjs` checks the real catalog; `web/scripts/enrichment-smoke.cjs` exercises synthetic source conflicts, missing data, filters, historical element selection, authenticated review decisions, readable codes, and mobile width in an isolated database. Provision its disposable fixture administrator (`browser-admin`, password `browser fixture administrator password`) first, or supply `APSIS_TEST_USERNAME` and `APSIS_TEST_PASSWORD`. Never create that fixture account in a real deployment. `web/scripts/accounts-smoke.cjs` uses a fresh disposable instance with that administrator to verify profile persistence/privacy, account creation and editing, forced password changes, disable/enable/delete, sessions, role enforcement, and mobile layout. These use Chromium and block external page requests. Synthetic fixtures under `internal/catalog/testdata/` are solely for verification and must not be imported into a real catalog. See [account setup and security](../accounts/README.md) for the first administrator, recovery, deployment settings, and authentication tests.

Historical weather checks cover GFZ quality/gaps, NOAA header-table compatibility, original bulletin preservation, explicit validity, overlapping/revised snapshots, raw provenance, bounded date queries, cross-source selection and legacy reproduction. The weather browser scenario uses synthetic offline GFZ/NOAA responses seeded by the test server and verifies capture/export/reproduction through the analysis worker.
