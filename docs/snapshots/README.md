# Raw snapshots and offline seeding


Managed raw payloads now follow a deployment-configured [retention policy](../retention/README.md): 30 days for accepted captures, 14 days for rejected captures, and daily cleanup. Latest accepted provider snapshots, conditional-pull baselines, pending captures, and explicit pins are protected. Preview with `docker compose exec app apsis snapshots-prune --dry-run`; inspect scheduling with `apsis snapshots-status`. Expiration metadata and all PostgreSQL source/orbital history remain retained.

Provider responses are retained under the Git-ignored `data/raw/` directory before parsing or OMM JSON-to-NDJSON conversion. Payloads are content-addressed by SHA-256; each capture has a JSON manifest alongside it:

```text
data/raw/
  omm-active/
    <sha256>.json
    <capture-time>-<sha256>.manifest.json
  satcat/
    <sha256>.csv
    <capture-time>-<sha256>.manifest.json
  gcat/
    <sha256>.tsv
    <capture-time>-<sha256>.manifest.json
  gcat-extended/...
  satcat-owners/...html
  satcat-sites/...html
  gcat-orgs/...tsv
```

Manifests retain provider, import kind, source label, URL when known, response hash and size, capture/snapshot timestamps, HTTP validators, pull-run ID, and validation outcome. Existing local files are explicitly marked `existing-local`; unknown fetch times are omitted instead of inferred. Duplicate payloads share one file, while capture manifests retain their own metadata. Raw snapshots remain outside Git, Docker build contexts, and the embedded browser assets.

Compose sets `APSIS_SNAPSHOT_DIR=/snapshots`; native commands can set that environment variable or pass `--snapshot-dir data/raw` to `pull`. Scheduled pulls use the same archive. An archive write failure stops the import and preserves the temporary download for recovery. Rejected responses remain archived for diagnosis, with their validation error. HTTP 304 reuses an existing verified raw payload instead of writing an empty response; if raw bytes are missing, the next eligible request obtains a full body.

Seed any database from the local archive without contacting providers:

```sh
docker compose exec app apsis seed
# Only one provider:
docker compose exec app apsis seed --provider satcat
# Native Go invocation, with DATABASE_URL configured:
go run ./cmd/apsis seed --snapshot-dir data/raw
```

The seed command checks all selected payload sizes and SHA-256 hashes before importing any file. Accepted snapshots import in snapshot/capture-time order; rejected or interrupted (`pending`) captures are reported and skipped. Repeating a seed is idempotent. Imports are atomic per snapshot, not one transaction across the whole bundle. Orbital history and source facts are reconstructed from the archive; operator review decisions and scheduler state are not raw data and are not restored by seeding. For testing, point `DATABASE_URL` at a disposable database. Seeding adds/deduplicates source data and does not truncate tables.

Raw OMM arrays can also be imported directly:

```sh
docker compose exec app apsis import --kind omm-json \
  --file /data/celestrak-active.response --source celestrak-active-local
```

For migration from earlier builds that discarded response bodies, an explicit one-time recovery is available:

```sh
docker compose exec app apsis pull --provider all --backfill-snapshots
```

This captures only providers with no verified archive, skips providers already present, and still respects provider failure pauses and serialization. CelesTrak and launch-feed backfills cannot bypass their request floors. For other providers, explicit missing-file recovery can make one request before the usual refresh interval; do not use it as a periodic refresh command. It records the request so subsequent normal pulls honor their usual floors from that time. The scheduler never uses this exception. Future normal pulls retain raw bodies automatically.
