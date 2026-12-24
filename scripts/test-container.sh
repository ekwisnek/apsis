#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
image="${APSIS_TEST_IMAGE:-apsis:ci}"
label="apsis-ci-${GITHUB_RUN_ID:-local}-$$"
network="${label}-network"
database="${label}-db"
application="${label}-app"
mkdir -p test-results
cleanup() {
  docker logs "$application" > test-results/container-app.log 2>&1 || true
  docker logs "$database" > test-results/container-db.log 2>&1 || true
  docker rm -f "$application" "$database" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
}
trap cleanup EXIT
# Build dependencies may use the network; the test app and DB cannot reach any
# upstream provider. No deployment Compose files or volumes participate.
docker pull postgres:17-alpine@sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325
docker network create --internal "$network" >/dev/null
docker run -d --name "$database" --network "$network" \
  --tmpfs /var/lib/postgresql/data \
  -e POSTGRES_USER=apsis_test -e POSTGRES_PASSWORD=apsis_test -e POSTGRES_DB=apsis_test \
  postgres:17-alpine@sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325 >/dev/null
for attempt in $(seq 1 30); do
  # The entrypoint starts a temporary socket-only server during initialization.
  # Wait for the final TCP listener used by the application container.
  if docker exec "$database" pg_isready -h 127.0.0.1 -U apsis_test -d apsis_test >/dev/null; then break; fi
  if [ "$attempt" = 30 ]; then exit 1; fi
  sleep 1
done
test "$(docker image inspect "$image" --format '{{.Config.User}}')" = apsis
database_url="postgres://apsis_test:apsis_test@${database}:5432/apsis_test?sslmode=disable"
docker run --rm --network "$network" -e DATABASE_URL="$database_url" \
  -v "$PWD/internal/catalog/testdata:/fixtures:ro" "$image" \
  import --kind omm --file /fixtures/omm.ndjson --source ci-container
# Without schedule configuration, serve never starts upstream ingestion.
docker run -d --name "$application" --network "$network" \
  -e DATABASE_URL="$database_url" "$image" serve >/dev/null
for attempt in $(seq 1 30); do
  if docker exec "$application" wget -qO- http://127.0.0.1:8080/api/health > test-results/container-health.json; then break; fi
  if [ "$attempt" = 30 ]; then exit 1; fi
  sleep 1
done
docker exec "$application" wget -qO- http://127.0.0.1:8080/ > test-results/container-index.html
docker exec "$application" wget -qO- http://127.0.0.1:8080/api/catalog > test-results/container-catalog.json
node - <<'JS'
const fs = require('node:fs'), assert = require('node:assert/strict');
assert.equal(JSON.parse(fs.readFileSync('test-results/container-health.json')).status, 'ok');
assert.equal(JSON.parse(fs.readFileSync('test-results/container-catalog.json')).length, 2);
assert.match(fs.readFileSync('test-results/container-index.html', 'utf8'), /<title>Apsis/);
console.log('PASS non-root deployment container, embedded HTML, PostgreSQL import and catalog on an internal network');
JS
